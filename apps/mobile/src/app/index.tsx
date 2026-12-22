import { useEffect, useState } from "react";
import {
  ActivityIndicator,
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  View,
} from "react-native";
import { Link } from "expo-router";
import { SafeAreaView } from "react-native-safe-area-context";
import * as Linking from "expo-linking";

import type {
  ConnectionSupervisorStatus,
  RoomSessionSnapshot,
} from "@linkptt/sdk";

import { useMobileRuntime } from "@/lib/mobile-runtime-provider";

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
      ? "Registrando canal..."
      : "Aguardando conexão";
  }

  switch (session.status) {
    case "desired":
      return "Aguardando entrada";

    case "joining":
      return "Entrando no canal...";

    case "joined":
      return "Participando do canal";

    case "leaving":
      return "Saindo do canal...";

    case "failed":
      return "Falha ao entrar no canal";
  }
}

// -----------------------------------------------------------------------------
// Screen
// -----------------------------------------------------------------------------

export default function HomeScreen() {
  const {
    rooms,
    backendStatus,
    backendError,
    connectionStatus,
    roomSessions,
    runtimeError,
    runtimeEvents,
    connectRuntime,
    retryRoomsLoading,
    audioPlayerState,
    audioError,
    startAudio,
    stopAudio,
  } = useMobileRuntime();

  const [status, setStatus] = useState<AppStatus>("checking");

  const [deviceRequest, setDeviceRequest] =
    useState<DeviceAuthorizationRequest | null>(null);

  const [error, setError] = useState<string | null>(null);
  const [audioActionBusy, setAudioActionBusy] = useState(false);
  const [audioActionError, setAudioActionError] = useState<string | null>(null);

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

        setError(
          describeError(cause, "Não foi possível recuperar sua sessão."),
        );

        setStatus("signed-out");
      }
    }

    void restoreSession();

    return () => {
      active = false;
    };
  }, []);

  // ---------------------------------------------------------------------------
  // Start global runtime after authentication
  // ---------------------------------------------------------------------------

  useEffect(() => {
    if (status === "authenticated") {
      void connectRuntime();
    }
  }, [status, connectRuntime]);

  // ---------------------------------------------------------------------------
  // Device authorization
  // ---------------------------------------------------------------------------

  async function openVerificationPage(request: DeviceAuthorizationRequest) {
    try {
      await Linking.openURL(request.verificationUrl);
    } catch {
      setError(
        "Não foi possível abrir o navegador. " +
          "Você ainda pode acessar a página de autorização manualmente.",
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

      // O efeito de autenticação iniciará o runtime global.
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

  async function toggleAudioPlayback() {
    if (audioActionBusy) return;

    setAudioActionBusy(true);
    setAudioActionError(null);

    try {
      if (audioPlayerState.status === "playing") {
        await stopAudio();
      } else {
        await startAudio();
      }
    } catch (cause) {
      setAudioActionError(
        describeError(cause, "Não foi possível alterar a recepção de áudio."),
      );
    } finally {
      setAudioActionBusy(false);
    }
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
                Entre com sua conta Fieldlink para acessar seus canais de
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
                    Carregando seus canais e conectando ao servidor...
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
                  {/* Global connection */}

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

                    <Text style={styles.connectionDescription}>
                      A conexão e o registro dos canais são mantidos pelo
                      runtime global durante a navegação pelo aplicativo.
                    </Text>

                    {runtimeError && (
                      <Text style={styles.error} accessibilityRole="alert">
                        {runtimeError}
                      </Text>
                    )}

                    <View style={styles.audioControl}>
                      <Text style={styles.roomListTitle}>
                        Recepção de áudio
                      </Text>

                      <Text style={styles.connectionDescription}>
                        {audioPlayerState.status === "playing"
                          ? "Recebendo áudio dos seus canais autorizados."
                          : audioPlayerState.status === "stopped"
                            ? "Recepção pausada."
                            : audioPlayerState.status === "disposed"
                              ? "Reprodutor de áudio encerrado."
                              : "Ative para ouvir todos os canais autorizados."}
                      </Text>

                      <Pressable
                        accessibilityRole="button"
                        disabled={
                          audioActionBusy ||
                          audioPlayerState.status === "disposed"
                        }
                        onPress={toggleAudioPlayback}
                        style={({ pressed }) => [
                          styles.audioButton,
                          audioPlayerState.status === "playing" &&
                            styles.audioButtonActive,
                          (audioActionBusy ||
                            audioPlayerState.status === "disposed") &&
                            styles.buttonDisabled,
                          pressed && styles.buttonPressed,
                        ]}
                      >
                        <Text style={styles.audioButtonText}>
                          {audioActionBusy
                            ? "AGUARDE..."
                            : audioPlayerState.status === "playing"
                              ? "SILENCIAR RECEPÇÃO"
                              : "ATIVAR RECEPÇÃO"}
                        </Text>
                      </Pressable>

                      {(audioActionError || audioError) && (
                        <Text style={styles.error} accessibilityRole="alert">
                          {audioActionError || audioError}
                        </Text>
                      )}
                    </View>
                  </View>

                  {/* Rooms */}

                  <View style={styles.backendResult}>
                    <Text style={styles.backendSuccess}>
                      Memberships consultadas.
                    </Text>

                    <Text style={styles.roomListTitle}>
                      Seus canais ({rooms.length})
                    </Text>

                    {rooms.length === 0 ? (
                      <Text style={styles.description}>
                        Nenhum canal possui membership ativa para esta conta.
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
                          <Link
                            key={room.id}
                            href={{
                              pathname: "/room/[id]",
                              params: { id: room.id },
                            }}
                            asChild
                          >
                            <Pressable
                              style={({ pressed }) => [
                                styles.roomItem,
                                pressed && styles.roomItemPressed,
                              ]}
                            >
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

                              <Text style={styles.openRoomText}>
                                Abrir canal →
                              </Text>
                            </Pressable>
                          </Link>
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
  audioControl: {
    marginTop: 12,
    paddingTop: 14,
    borderTopWidth: 1,
    borderTopColor: "#23344D",
    gap: 8,
  },

  audioButton: {
    marginTop: 4,
    paddingVertical: 14,
    paddingHorizontal: 16,
    alignItems: "center",
    borderRadius: 10,
    backgroundColor: "#2563EB",
  },

  audioButtonActive: {
    backgroundColor: "#334155",
  },

  audioButtonText: {
    color: "#FFFFFF",
    fontSize: 13,
    fontWeight: "700",
    letterSpacing: 0.5,
  },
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

  connectionDescription: {
    color: "#64748B",
    fontSize: 11,
    lineHeight: 17,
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

  roomItemPressed: {
    opacity: 0.7,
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

  openRoomText: {
    marginTop: 12,
    color: "#60A5FA",
    fontSize: 13,
    fontWeight: "700",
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
