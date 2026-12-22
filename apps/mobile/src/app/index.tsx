import { useCallback, useEffect, useRef, useState } from "react";
import {
  ActivityIndicator,
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  View,
} from "react-native";
import { SafeAreaView } from "react-native-safe-area-context";
import * as Linking from "expo-linking";

import type {
  ConnectionSupervisorStatus,
  RoomSessionSnapshot,
} from "@linkptt/sdk";

import { getMyRooms, type LinkPTTRoom } from "@/lib/linkptt.api";

import {
  createMobileLinkPTTRuntime,
  type MobileLinkPTTRuntime,
} from "@/lib/mobile-linkptt-runtime";

import {
  getStoredSession,
  pollDeviceAuthorization,
  requestDeviceAuthorization,
  type DeviceAuthorizationRequest,
} from "@/lib/device-auth";

// -----------------------------------------------------------------------------
// Types
// -----------------------------------------------------------------------------

type AppStatus =
  | "checking"
  | "signed-out"
  | "requesting"
  | "awaiting-approval"
  | "polling"
  | "authenticated";

type BackendStatus = "idle" | "checking" | "ready";

type RuntimeEvent = {
  id: number;
  message: string;
};

// -----------------------------------------------------------------------------
// Helpers
// -----------------------------------------------------------------------------

function describeError(cause: unknown, fallback: string): string {
  return cause instanceof Error && cause.message ? cause.message : fallback;
}

function connectionStatusLabel(status: ConnectionSupervisorStatus): string {
  switch (status) {
    case "idle":
      return "Aguardando conexão";

    case "connecting":
      return "Conectando ao servidor...";

    case "connected":
      return "Conectado ao servidor";

    case "reconnecting":
      return "Conexão perdida. Tentando novamente...";

    case "stopped":
      return "Conexão encerrada";
  }
}

function roomStatusLabel(
  session: RoomSessionSnapshot | undefined,
  connection: ConnectionSupervisorStatus,
): string {
  if (!session) {
    return connection === "connected"
      ? "Registrando sala..."
      : "Aguardando conexão";
  }

  switch (session.status) {
    case "desired":
      return "Aguardando entrada";

    case "joining":
      return "Entrando na sala...";

    case "joined":
      return "Participando da sala";

    case "leaving":
      return "Saindo da sala...";

    case "failed":
      return "Falha ao entrar na sala";
  }
}

// -----------------------------------------------------------------------------
// Screen
// -----------------------------------------------------------------------------

export default function HomeScreen() {
  // Authentication
  const [status, setStatus] = useState<AppStatus>("checking");

  const [deviceRequest, setDeviceRequest] =
    useState<DeviceAuthorizationRequest | null>(null);

  const [error, setError] = useState<string | null>(null);

  // Backend
  const [backendStatus, setBackendStatus] = useState<BackendStatus>("idle");

  const [rooms, setRooms] = useState<LinkPTTRoom[]>([]);

  const [backendError, setBackendError] = useState<string | null>(null);

  const [roomsRetry, setRoomsRetry] = useState(0);

  // Runtime
  const [connectionStatus, setConnectionStatus] =
    useState<ConnectionSupervisorStatus>("idle");

  const [roomSessions, setRoomSessions] = useState<
    readonly RoomSessionSnapshot[]
  >([]);

  const [runtimeError, setRuntimeError] = useState<string | null>(null);

  const [runtimeEvents, setRuntimeEvents] = useState<RuntimeEvent[]>([]);

  // References
  const runtimeRef = useRef<MobileLinkPTTRuntime | null>(null);

  const runtimeUnsubscribersRef = useRef<Array<() => void>>([]);

  const runtimeEventIdRef = useRef(0);

  const roomsLoadGenerationRef = useRef(0);

  // ---------------------------------------------------------------------------
  // Runtime events
  // ---------------------------------------------------------------------------

  const appendRuntimeEvent = useCallback((message: string) => {
    const event: RuntimeEvent = {
      id: ++runtimeEventIdRef.current,
      message,
    };

    setRuntimeEvents((current) => [event, ...current].slice(0, 8));
  }, []);

  // ---------------------------------------------------------------------------
  // Create and start the mobile runtime
  // ---------------------------------------------------------------------------

  const startMobileRuntime = useCallback(
    (authorizedRooms: readonly LinkPTTRoom[]) => {
      if (runtimeRef.current) {
        return;
      }

      setRuntimeError(null);
      setRuntimeEvents([]);
      setRoomSessions([]);

      const runtime = createMobileLinkPTTRuntime({
        onFatalError: (cause) => {
          setRuntimeError(
            describeError(cause, "Falha inesperada no runtime mobile."),
          );
        },
      });

      runtimeRef.current = runtime;

      const syncRooms = () => {
        setRoomSessions([...runtime.sessions.getRooms()]);
      };

      runtimeUnsubscribersRef.current = [
        // Connection state
        runtime.supervisor.on("state", (snapshot) => {
          setConnectionStatus(snapshot.status);

          if (snapshot.status === "connected") {
            setRuntimeError(null);

            appendRuntimeEvent("Conexão com o servidor estabelecida.");
          }

          if (snapshot.status === "reconnecting") {
            appendRuntimeEvent("Conexão perdida. Iniciando reconexão.");

            setRuntimeError(
              describeError(
                snapshot.lastError,
                "Não foi possível manter a conexão.",
              ),
            );
          }
        }),

        // Room state
        runtime.sessions.on("room.state", syncRooms),

        // Successful room join
        runtime.sessions.on("room.joined", (session) => {
          appendRuntimeEvent(`Entrada confirmada na sala ${session.roomId}.`);
        }),

        // Room errors
        runtime.sessions.on("room.error", (event) => {
          appendRuntimeEvent(
            `Falha na operação ${event.operation}: ${event.roomId}.`,
          );

          setRuntimeError(
            describeError(event.error, "Falha ao entrar na sala."),
          );
        }),

        // Participant joined
        runtime.sessions.on("room.participant.joined", (event) => {
          appendRuntimeEvent(
            `${event.displayName || event.participantId} entrou em ${event.roomId}.`,
          );
        }),

        // Participant left
        runtime.sessions.on("room.participant.left", (event) => {
          appendRuntimeEvent(
            `${event.displayName || event.participantId} saiu de ${event.roomId}.`,
          );
        }),
      ];

      setConnectionStatus(runtime.supervisor.state.status);

      // The runtime requests a fresh WebSocket ticket and joins
      // all authorized rooms after the connection is established.
      runtime.start(authorizedRooms.map((room) => room.id));
    },
    [appendRuntimeEvent],
  );

  // ---------------------------------------------------------------------------
  // Restore authentication session
  // ---------------------------------------------------------------------------

  useEffect(() => {
    let active = true;

    async function restoreSession() {
      try {
        const session = await getStoredSession();

        if (!active) {
          return;
        }

        setStatus(session ? "authenticated" : "signed-out");
      } catch (cause) {
        if (!active) {
          return;
        }

        setError(describeError(cause, "Não foi possível recuperar a sessão."));

        setStatus("signed-out");
      }
    }

    void restoreSession();

    return () => {
      active = false;
    };
  }, []);

  // ---------------------------------------------------------------------------
  // Automatically load authorized rooms after authentication
  // ---------------------------------------------------------------------------

  useEffect(() => {
    if (status !== "authenticated") {
      return;
    }

    let active = true;

    const generation = ++roomsLoadGenerationRef.current;

    setBackendStatus("checking");
    setBackendError(null);
    setRuntimeError(null);
    setRooms([]);

    async function loadAuthorizedRooms() {
      try {
        // getMyRooms retrieves the authenticated user's active memberships.
        const authorizedRooms = await getMyRooms();

        // Ignore obsolete responses.
        if (!active || generation !== roomsLoadGenerationRef.current) {
          return;
        }

        setRooms(authorizedRooms);
        setBackendStatus("ready");

        // Start the WebSocket runtime automatically.
        startMobileRuntime(authorizedRooms);
      } catch (cause) {
        if (!active || generation !== roomsLoadGenerationRef.current) {
          return;
        }

        setBackendError(
          describeError(cause, "Falha ao carregar suas salas do LinkPTT."),
        );

        setBackendStatus("idle");
      }
    }

    void loadAuthorizedRooms();

    return () => {
      active = false;

      if (roomsLoadGenerationRef.current === generation) {
        roomsLoadGenerationRef.current += 1;
      }
    };
  }, [status, roomsRetry, startMobileRuntime]);

  // ---------------------------------------------------------------------------
  // Cleanup runtime when the screen is unmounted
  // ---------------------------------------------------------------------------

  useEffect(() => {
    return () => {
      for (const unsubscribe of runtimeUnsubscribersRef.current) {
        unsubscribe();
      }

      runtimeUnsubscribersRef.current = [];

      const runtime = runtimeRef.current;

      runtimeRef.current = null;

      if (runtime) {
        void runtime.dispose();
      }
    };
  }, []);

  // ---------------------------------------------------------------------------
  // Device authorization
  // ---------------------------------------------------------------------------

  async function openVerificationPage(request: DeviceAuthorizationRequest) {
    try {
      await Linking.openURL(request.verificationUrl);
    } catch {
      setError(
        "Não foi possível abrir o navegador. " +
          "Você ainda pode acessar a página manualmente.",
      );
    }
  }

  async function startAuthorization() {
    setError(null);
    setStatus("requesting");

    try {
      const request = await requestDeviceAuthorization();

      setDeviceRequest(request);
      setStatus("awaiting-approval");

      await openVerificationPage(request);
    } catch (cause) {
      setError(
        describeError(cause, "Não foi possível iniciar a autenticação."),
      );

      setStatus("signed-out");
    }
  }

  async function completeAuthorization() {
    if (!deviceRequest) {
      return;
    }

    setError(null);
    setStatus("polling");

    try {
      await pollDeviceAuthorization(deviceRequest);

      setDeviceRequest(null);

      // The automatic room-loading effect will run after this change.
      setStatus("authenticated");
    } catch (cause) {
      setError(
        describeError(cause, "Não foi possível concluir a autenticação."),
      );

      setStatus("signed-out");
      setDeviceRequest(null);
    }
  }

  function cancelAuthorization() {
    setDeviceRequest(null);
    setError(null);
    setStatus("signed-out");
  }

  function retryRoomsLoading() {
    setBackendError(null);
    setRoomsRetry((current) => current + 1);
  }

  const busy =
    status === "checking" || status === "requesting" || status === "polling";

  // ---------------------------------------------------------------------------
  // Render
  // ---------------------------------------------------------------------------

  return (
    <SafeAreaView style={styles.safeArea}>
      <ScrollView
        contentContainerStyle={styles.container}
        keyboardShouldPersistTaps="handled"
      >
        {/* Brand */}

        <View style={styles.logo}>
          <Text style={styles.logoText}>L</Text>
        </View>

        <Text style={styles.title}>LinkPTT</Text>

        <Text style={styles.subtitle}>Comunicação Push-to-Talk</Text>

        {/* Main card */}

        <View style={styles.card}>
          <Text style={styles.cardTitle}>LinkPTT Mobile</Text>

          {/* Checking stored session */}

          {status === "checking" && (
            <View style={styles.feedback}>
              <ActivityIndicator color="#60A5FA" />

              <Text style={styles.description}>Verificando sua sessão...</Text>
            </View>
          )}

          {/* Signed out */}

          {status === "signed-out" && (
            <>
              <Text style={styles.description}>
                Entre com sua conta Fieldlink para acessar suas salas de
                comunicação.
              </Text>

              <Pressable
                style={({ pressed }) => [
                  styles.button,
                  pressed && styles.buttonPressed,
                  busy && styles.buttonDisabled,
                ]}
                onPress={startAuthorization}
                disabled={busy}
              >
                <Text style={styles.buttonText}>Entrar com Fieldlink</Text>
              </Pressable>
            </>
          )}

          {/* Requesting authorization */}

          {status === "requesting" && (
            <View style={styles.feedback}>
              <ActivityIndicator color="#60A5FA" />

              <Text style={styles.description}>Solicitando autorização...</Text>
            </View>
          )}

          {/* Waiting for approval */}

          {status === "awaiting-approval" && deviceRequest && (
            <>
              <Text style={styles.description}>
                Acesse o Fieldlink Identity no navegador e informe o código
                abaixo para autorizar este dispositivo.
              </Text>

              <View style={styles.codeContainer}>
                <Text style={styles.codeLabel}>CÓDIGO DE AUTORIZAÇÃO</Text>

                <Text selectable style={styles.code}>
                  {deviceRequest.userCode}
                </Text>
              </View>

              <Pressable
                style={({ pressed }) => [
                  styles.button,
                  pressed && styles.buttonPressed,
                ]}
                onPress={() => openVerificationPage(deviceRequest)}
              >
                <Text style={styles.buttonText}>
                  Abrir página de autorização
                </Text>
              </Pressable>

              <Pressable
                style={({ pressed }) => [
                  styles.secondaryButton,
                  pressed && styles.buttonPressed,
                ]}
                onPress={completeAuthorization}
              >
                <Text style={styles.secondaryButtonText}>Já autorizei</Text>
              </Pressable>

              <Pressable
                style={styles.cancelButton}
                onPress={cancelAuthorization}
              >
                <Text style={styles.cancelButtonText}>Cancelar</Text>
              </Pressable>
            </>
          )}

          {/* Polling authorization */}

          {status === "polling" && (
            <View style={styles.feedback}>
              <ActivityIndicator color="#60A5FA" />

              <Text style={styles.description}>
                Aguardando confirmação do Identity...
              </Text>
            </View>
          )}

          {/* Authenticated */}

          {status === "authenticated" && (
            <>
              <View style={styles.feedback}>
                <View style={styles.successIndicator} />

                <Text style={styles.authenticatedTitle}>
                  Dispositivo autenticado
                </Text>

                <Text style={styles.description}>
                  Sua sessão está armazenada com segurança.
                </Text>
              </View>

              {/* Loading rooms */}

              {backendStatus === "checking" && (
                <View style={styles.feedback}>
                  <ActivityIndicator color="#60A5FA" />

                  <Text style={styles.description}>
                    Carregando suas salas e conectando ao servidor...
                  </Text>
                </View>
              )}

              {/* API error */}

              {backendError && (
                <>
                  <Text style={styles.error} accessibilityRole="alert">
                    {backendError}
                  </Text>

                  <Pressable
                    style={({ pressed }) => [
                      styles.button,
                      pressed && styles.buttonPressed,
                    ]}
                    onPress={retryRoomsLoading}
                  >
                    <Text style={styles.buttonText}>Tentar novamente</Text>
                  </Pressable>
                </>
              )}

              {/* Backend ready */}

              {backendStatus === "ready" && (
                <>
                  {/* Connection */}

                  <View style={styles.connectionPanel}>
                    <Text style={styles.roomListTitle}>
                      Conexão com o servidor
                    </Text>

                    <View style={styles.connectionRow}>
                      <View
                        style={[
                          styles.connectionIndicator,
                          connectionStatus === "connected" &&
                            styles.connectionIndicatorConnected,
                          connectionStatus === "reconnecting" &&
                            styles.connectionIndicatorReconnecting,
                        ]}
                      />

                      <Text style={styles.connectionText}>
                        {connectionStatusLabel(connectionStatus)}
                      </Text>
                    </View>

                    {runtimeError && (
                      <Text style={styles.error} accessibilityRole="alert">
                        {runtimeError}
                      </Text>
                    )}
                  </View>

                  {/* Rooms */}

                  <View style={styles.backendResult}>
                    <Text style={styles.backendSuccess}>
                      Memberships consultadas.
                    </Text>

                    <Text style={styles.roomListTitle}>
                      Suas salas ({rooms.length})
                    </Text>

                    {rooms.length === 0 ? (
                      <Text style={styles.description}>
                        Nenhuma sala possui membership ativa para esta conta.
                      </Text>
                    ) : (
                      rooms.map((room) => {
                        const session = roomSessions.find(
                          (item) => item.roomId === room.id,
                        );

                        const participantCount =
                          session?.participants?.length ??
                          room.participants.length;

                        return (
                          <View key={room.id} style={styles.roomItem}>
                            <Text style={styles.roomName}>{room.name}</Text>

                            <Text style={styles.roomDescription}>
                              {room.description || "Sem descrição"}
                            </Text>

                            <Text style={styles.roomMeta}>
                              {participantCount} participante(s)
                            </Text>

                            <Text style={styles.roomSessionStatus}>
                              {roomStatusLabel(session, connectionStatus)}
                            </Text>
                          </View>
                        );
                      })
                    )}
                  </View>

                  {/* Recent activity */}

                  {runtimeEvents.length > 0 && (
                    <View style={styles.eventPanel}>
                      <Text style={styles.roomListTitle}>
                        Atividade recente
                      </Text>

                      {runtimeEvents.map((event) => (
                        <Text key={event.id} style={styles.runtimeEvent}>
                          {event.message}
                        </Text>
                      ))}
                    </View>
                  )}
                </>
              )}
            </>
          )}

          {/* Authentication errors */}

          {error && (
            <Text style={styles.error} accessibilityRole="alert">
              {error}
            </Text>
          )}
        </View>

        <Text style={styles.footer}>Comunicação sem limites.</Text>
      </ScrollView>
    </SafeAreaView>
  );
}

// -----------------------------------------------------------------------------
// Styles
// -----------------------------------------------------------------------------

const styles = StyleSheet.create({
  safeArea: {
    flex: 1,
    backgroundColor: "#0B1220",
  },

  container: {
    flexGrow: 1,
    alignItems: "center",
    justifyContent: "center",
    padding: 28,
  },

  logo: {
    width: 68,
    height: 68,
    borderRadius: 20,
    alignItems: "center",
    justifyContent: "center",
    backgroundColor: "#2563EB",
  },

  logoText: {
    color: "#FFFFFF",
    fontSize: 34,
    fontWeight: "700",
  },

  title: {
    marginTop: 18,
    color: "#F8FAFC",
    fontSize: 34,
    fontWeight: "700",
  },

  subtitle: {
    marginTop: 6,
    color: "#94A3B8",
    fontSize: 15,
  },

  card: {
    width: "100%",
    marginTop: 42,
    padding: 24,
    borderRadius: 20,
    backgroundColor: "#111C2E",
    borderWidth: 1,
    borderColor: "#23344D",
  },

  cardTitle: {
    color: "#F8FAFC",
    fontSize: 19,
    fontWeight: "600",
  },

  description: {
    marginTop: 12,
    color: "#94A3B8",
    fontSize: 14,
    lineHeight: 22,
  },

  button: {
    marginTop: 24,
    paddingVertical: 15,
    paddingHorizontal: 18,
    borderRadius: 12,
    alignItems: "center",
    backgroundColor: "#2563EB",
  },

  buttonPressed: {
    opacity: 0.75,
  },

  buttonDisabled: {
    opacity: 0.5,
  },

  buttonText: {
    color: "#FFFFFF",
    fontWeight: "700",
    fontSize: 15,
  },

  secondaryButton: {
    marginTop: 12,
    paddingVertical: 14,
    borderRadius: 12,
    alignItems: "center",
    backgroundColor: "#1E293B",
    borderWidth: 1,
    borderColor: "#334155",
  },

  secondaryButtonText: {
    color: "#E2E8F0",
    fontWeight: "600",
    fontSize: 14,
  },

  codeContainer: {
    marginTop: 24,
    padding: 18,
    alignItems: "center",
    borderRadius: 14,
    backgroundColor: "#0B1220",
    borderWidth: 1,
    borderColor: "#334155",
  },

  codeLabel: {
    color: "#94A3B8",
    fontSize: 10,
    fontWeight: "700",
    letterSpacing: 1.5,
  },

  code: {
    marginTop: 12,
    color: "#F8FAFC",
    fontSize: 30,
    fontWeight: "700",
    letterSpacing: 4,
  },

  cancelButton: {
    alignItems: "center",
    marginTop: 20,
    padding: 8,
  },

  cancelButtonText: {
    color: "#94A3B8",
    fontSize: 13,
  },

  feedback: {
    marginTop: 20,
    alignItems: "center",
    gap: 10,
  },

  successIndicator: {
    width: 10,
    height: 10,
    borderRadius: 5,
    backgroundColor: "#22C55E",
  },

  authenticatedTitle: {
    color: "#F8FAFC",
    fontSize: 17,
    fontWeight: "600",
  },

  error: {
    marginTop: 18,
    color: "#FCA5A5",
    fontSize: 13,
    lineHeight: 19,
  },

  connectionPanel: {
    marginTop: 22,
    padding: 14,
    borderRadius: 12,
    backgroundColor: "#0B1220",
    borderWidth: 1,
    borderColor: "#334155",
    gap: 10,
  },

  connectionRow: {
    flexDirection: "row",
    alignItems: "center",
    gap: 10,
  },

  connectionIndicator: {
    width: 10,
    height: 10,
    borderRadius: 5,
    backgroundColor: "#64748B",
  },

  connectionIndicatorConnected: {
    backgroundColor: "#22C55E",
  },

  connectionIndicatorReconnecting: {
    backgroundColor: "#F59E0B",
  },

  connectionText: {
    color: "#E2E8F0",
    fontSize: 13,
  },

  backendResult: {
    marginTop: 22,
    gap: 12,
  },

  backendSuccess: {
    color: "#86EFAC",
    fontSize: 13,
    fontWeight: "600",
  },

  roomListTitle: {
    marginTop: 8,
    color: "#F8FAFC",
    fontSize: 16,
    fontWeight: "600",
  },

  roomItem: {
    padding: 14,
    borderRadius: 12,
    backgroundColor: "#0B1220",
    borderWidth: 1,
    borderColor: "#334155",
  },

  roomName: {
    color: "#F8FAFC",
    fontSize: 15,
    fontWeight: "600",
  },

  roomDescription: {
    marginTop: 5,
    color: "#94A3B8",
    fontSize: 12,
  },

  roomMeta: {
    marginTop: 8,
    color: "#64748B",
    fontSize: 11,
  },

  roomSessionStatus: {
    marginTop: 8,
    color: "#60A5FA",
    fontSize: 12,
    fontWeight: "600",
  },

  eventPanel: {
    marginTop: 22,
    gap: 10,
  },

  runtimeEvent: {
    color: "#94A3B8",
    fontSize: 12,
    lineHeight: 18,
  },

  footer: {
    marginTop: 34,
    color: "#64748B",
    fontSize: 12,
  },
});
