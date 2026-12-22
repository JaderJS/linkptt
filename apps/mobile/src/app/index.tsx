import { useEffect, useState } from "react";
import {
  ActivityIndicator,
  Pressable,
  StyleSheet,
  Text,
  View,
} from "react-native";
import { SafeAreaView } from "react-native-safe-area-context";
import * as Linking from "expo-linking";

import { validateLinkPTTAccess, type LinkPTTRoom } from "@/lib/linkptt.api";

import {
  getStoredSession,
  pollDeviceAuthorization,
  requestDeviceAuthorization,
  type DeviceAuthorizationRequest,
} from "@/lib/device-auth";

type AppStatus =
  | "checking"
  | "signed-out"
  | "requesting"
  | "awaiting-approval"
  | "polling"
  | "authenticated";

export default function HomeScreen() {
  const [status, setStatus] = useState<AppStatus>("checking");
  const [deviceRequest, setDeviceRequest] =
    useState<DeviceAuthorizationRequest | null>(null);
  const [error, setError] = useState<string | null>(null);
  type BackendStatus = "idle" | "checking" | "ready";

  const [backendStatus, setBackendStatus] = useState<BackendStatus>("idle");

  const [rooms, setRooms] = useState<LinkPTTRoom[]>([]);
  const [ticketExpiresAt, setTicketExpiresAt] = useState<string | null>(null);
  const [backendError, setBackendError] = useState<string | null>(null);

  useEffect(() => {
    let active = true;

    async function restoreSession() {
      try {
        const session = await getStoredSession();

        if (active) {
          setStatus(session ? "authenticated" : "signed-out");
        }
      } catch (cause) {
        if (active) {
          setError(
            cause instanceof Error
              ? cause.message
              : "Não foi possível recuperar a sessão.",
          );
          setStatus("signed-out");
        }
      }
    }

    void restoreSession();

    return () => {
      active = false;
    };
  }, []);

  async function validateBackend() {
    if (backendStatus === "checking") return;

    setBackendStatus("checking");
    setBackendError(null);
    setRooms([]);
    setTicketExpiresAt(null);

    try {
      const result = await validateLinkPTTAccess();

      setRooms(result.rooms);
      setTicketExpiresAt(result.ticketExpiresAt);
      setBackendStatus("ready");
    } catch (cause) {
      setBackendError(
        cause instanceof Error
          ? cause.message
          : "Falha ao validar acesso ao LinkPTT.",
      );
      setBackendStatus("idle");
    }
  }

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
        cause instanceof Error
          ? cause.message
          : "Não foi possível iniciar a autenticação.",
      );
      setStatus("signed-out");
    }
  }

  async function completeAuthorization() {
    if (!deviceRequest) return;

    setError(null);
    setStatus("polling");

    try {
      await pollDeviceAuthorization(deviceRequest);

      setDeviceRequest(null);
      setStatus("authenticated");
    } catch (cause) {
      setError(
        cause instanceof Error
          ? cause.message
          : "Não foi possível concluir a autenticação.",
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

  const busy =
    status === "checking" || status === "requesting" || status === "polling";

  return (
    <SafeAreaView style={styles.safeArea}>
      <View style={styles.container}>
        <View style={styles.logo}>
          <Text style={styles.logoText}>L</Text>
        </View>

        <Text style={styles.title}>LinkPTT</Text>
        <Text style={styles.subtitle}>Comunicação Push-to-Talk</Text>

        <View style={styles.card}>
          <Text style={styles.cardTitle}>LinkPTT Mobile</Text>

          {status === "checking" && (
            <View style={styles.feedback}>
              <ActivityIndicator color="#60A5FA" />
              <Text style={styles.description}>Verificando sua sessão...</Text>
            </View>
          )}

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

          {status === "requesting" && (
            <View style={styles.feedback}>
              <ActivityIndicator color="#60A5FA" />
              <Text style={styles.description}>Solicitando autorização...</Text>
            </View>
          )}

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

          {status === "polling" && (
            <View style={styles.feedback}>
              <ActivityIndicator color="#60A5FA" />

              <Text style={styles.description}>
                Aguardando confirmação do Identity...
              </Text>
            </View>
          )}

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

              <Pressable
                style={({ pressed }) => [
                  styles.button,
                  pressed && styles.buttonPressed,
                  backendStatus === "checking" && styles.buttonDisabled,
                ]}
                onPress={validateBackend}
                disabled={backendStatus === "checking"}
              >
                {backendStatus === "checking" ? (
                  <ActivityIndicator color="#FFFFFF" />
                ) : (
                  <Text style={styles.buttonText}>
                    Validar acesso ao LinkPTT
                  </Text>
                )}
              </Pressable>

              {backendError && (
                <Text style={styles.error} accessibilityRole="alert">
                  {backendError}
                </Text>
              )}

              {backendStatus === "ready" && (
                <View style={styles.backendResult}>
                  <Text style={styles.backendSuccess}>
                    API autenticada e ticket emitido.
                  </Text>

                  <Text style={styles.roomListTitle}>
                    Suas salas ({rooms.length})
                  </Text>

                  {rooms.length === 0 ? (
                    <Text style={styles.description}>
                      Nenhuma sala possui membership ativa para esta conta.
                    </Text>
                  ) : (
                    rooms.map((room) => (
                      <View key={room.id} style={styles.roomItem}>
                        <Text style={styles.roomName}>{room.name}</Text>

                        <Text style={styles.roomDescription}>
                          {room.description || "Sem descrição"}
                        </Text>

                        <Text style={styles.roomMeta}>
                          {room.participants.length} participante(s) ·{" "}
                          {room.status}
                        </Text>
                      </View>
                    ))
                  )}

                  {ticketExpiresAt && (
                    <Text style={styles.ticketInfo}>
                      Ticket emitido. Expira às{" "}
                      {new Date(ticketExpiresAt).toLocaleTimeString("pt-BR")}.
                    </Text>
                  )}
                </View>
              )}
            </>
          )}

          {error && (
            <Text style={styles.error} accessibilityRole="alert">
              {error}
            </Text>
          )}
        </View>

        <Text style={styles.footer}>Comunicação sem limites.</Text>
      </View>
    </SafeAreaView>
  );
}

const styles = StyleSheet.create({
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
  ticketInfo: {
    color: "#94A3B8",
    fontSize: 11,
  },
  safeArea: {
    flex: 1,
    backgroundColor: "#0B1220",
  },
  container: {
    flex: 1,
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
  footer: {
    marginTop: 34,
    color: "#64748B",
    fontSize: 12,
  },
});
