import { useEffect, useMemo, useRef, useState } from "react";
import {
  ActivityIndicator,
  Pressable,
  StyleSheet,
  Text,
  View,
  useWindowDimensions,
} from "react-native";
import { Link, useLocalSearchParams } from "expo-router";
import { SafeAreaView } from "react-native-safe-area-context";

import { useMobileRuntime } from "@/lib/mobile-runtime-provider";

type RoomTab = "participants" | "information";

function describeError(cause: unknown): string {
  return cause instanceof Error
    ? cause.message
    : "Ocorreu uma falha no controle do PTT.";
}

function connectionLabel(status: string): string {
  switch (status) {
    case "connected":
      return "Conectado";

    case "connecting":
      return "Conectando...";

    case "reconnecting":
      return "Reconectando...";

    default:
      return "Desconectado";
  }
}

function sessionLabel(status: string | undefined): string {
  switch (status) {
    case "joined":
      return "Participando do canal";

    case "joining":
      return "Entrando no canal...";

    case "leaving":
      return "Saindo do canal...";

    case "failed":
      return "Falha ao entrar no canal";

    default:
      return "Aguardando entrada no canal";
  }
}

export default function RoomScreen() {
  const { id } = useLocalSearchParams<{ id: string }>();
  const { width, height } = useWindowDimensions();

  const {
    rooms,
    backendStatus,
    backendError,
    connectionStatus,
    roomSessions,
    floorState,
    runtimeError,
    requestFloor,
    releaseFloor,
  } = useMobileRuntime();

  const [activeTab, setActiveTab] = useState<RoomTab>("participants");

  const [actionError, setActionError] = useState<string | null>(null);

  const pressingRef = useRef(false);

  const room = rooms.find((item) => item.id === id);

  const session = roomSessions.find((item) => item.roomId === id);

  // ---------------------------------------------------------------------------
  // Responsive PTT size
  // ---------------------------------------------------------------------------

  const pttSize = Math.max(148, Math.min(212, width - 104, height * 0.24));

  // ---------------------------------------------------------------------------
  // Floor control state
  // ---------------------------------------------------------------------------

  const floorOperationActive =
    floorState.status === "requesting" ||
    floorState.status === "granted" ||
    floorState.status === "renewing" ||
    floorState.status === "releasing";

  const floorBusyInAnotherRoom =
    floorOperationActive && floorState.roomId !== id;

  const canRequestFloor =
    connectionStatus === "connected" &&
    session?.status === "joined" &&
    !floorBusyInAnotherRoom;

  const hasLocalFloor =
    floorState.roomId === id &&
    (floorState.status === "granted" || floorState.status === "renewing");

  const isRequesting =
    floorState.roomId === id && floorState.status === "requesting";

  const isReleasing =
    floorState.roomId === id && floorState.status === "releasing";

  const floorLabel = useMemo(() => {
    if (floorBusyInAnotherRoom) {
      return "O direito de fala está em uso em outro canal.";
    }

    if (floorState.roomId === id) {
      switch (floorState.status) {
        case "requesting":
          return "Solicitando direito de fala...";

        case "granted":
          return "Direito de fala concedido. Áudio ainda não conectado.";

        case "renewing":
          return "Renovando autorização...";

        case "releasing":
          return "Liberando direito de fala...";

        case "denied":
          return floorState.denial?.message ?? "Solicitação negada.";

        case "expired":
          return "O direito de fala expirou.";

        case "failed":
          return describeError(floorState.error);

        case "lost":
          return "O direito de fala foi perdido.";

        default:
          return "Segure o botão para solicitar o piso.";
      }
    }

    if (session?.floor.status === "held") {
      return "Outro participante está com o direito de fala.";
    }

    return "Segure o botão para solicitar o piso.";
  }, [floorBusyInAnotherRoom, floorState, id, session]);

  const pttText = floorBusyInAnotherRoom
    ? "OUTRO CANAL EM USO"
    : isRequesting
      ? "SOLICITANDO..."
      : isReleasing
        ? "LIBERANDO..."
        : hasLocalFloor
          ? "PISO CONCEDIDO"
          : "PRESSIONE PARA FALAR";

  // ---------------------------------------------------------------------------
  // Participants
  // ---------------------------------------------------------------------------

  const participants = useMemo(() => {
    if (session?.participantDetails?.length) {
      return session.participantDetails.map((participant) => ({
        id: participant.participantId,
        name: participant.displayName || participant.participantId,
      }));
    }

    return (session?.participants ?? room?.participants ?? []).map(
      (participantId) => ({
        id: participantId,
        name: participantId,
      }),
    );
  }, [session, room]);

  // ---------------------------------------------------------------------------
  // PTT handlers
  // ---------------------------------------------------------------------------

  useEffect(() => {
    if (hasLocalFloor) {
      setActionError(null);
    }
  }, [hasLocalFloor]);

  function handlePressIn() {
    if (!canRequestFloor || pressingRef.current) {
      return;
    }

    pressingRef.current = true;
    setActionError(null);

    void requestFloor(id).catch((cause) => {
      setActionError(describeError(cause));
    });
  }

  function handlePressOut() {
    if (!pressingRef.current) {
      return;
    }

    pressingRef.current = false;

    void releaseFloor(id).catch((cause) => {
      setActionError(describeError(cause));
    });
  }

  // Garante a liberação caso a tela seja desmontada durante a pressão.
  useEffect(() => {
    return () => {
      if (pressingRef.current) {
        pressingRef.current = false;
        void releaseFloor(id).catch(() => {});
      }
    };
  }, [id, releaseFloor]);

  // ---------------------------------------------------------------------------
  // Loading and error states
  // ---------------------------------------------------------------------------

  if (backendStatus === "checking") {
    return (
      <SafeAreaView style={styles.safeArea}>
        <View style={styles.center}>
          <ActivityIndicator color="#60A5FA" />
          <Text style={styles.secondaryText}>Carregando canal...</Text>
        </View>
      </SafeAreaView>
    );
  }

  if (backendError) {
    return (
      <SafeAreaView style={styles.safeArea}>
        <View style={styles.center}>
          <Text style={styles.error}>{backendError}</Text>

          <Link href="/" style={styles.backLink}>
            <Text>Voltar aos canais</Text>
          </Link>
        </View>
      </SafeAreaView>
    );
  }

  if (!room) {
    return (
      <SafeAreaView style={styles.safeArea}>
        <View style={styles.center}>
          <Text style={styles.title}>Canal não encontrado</Text>

          <Text style={styles.secondaryText}>
            Este canal não está disponível na sua lista de salas.
          </Text>

          <Link href="/" style={styles.backLink}>
            <Text>Voltar aos canais</Text>
          </Link>
        </View>
      </SafeAreaView>
    );
  }

  // ---------------------------------------------------------------------------
  // Main screen
  // ---------------------------------------------------------------------------

  return (
    <SafeAreaView style={styles.safeArea}>
      <View style={styles.screen}>
        {/* Header */}

        <View style={styles.header}>
          <Link href="/" style={styles.backButton}>
            <Text style={styles.backButtonText}>‹</Text>
          </Link>

          <View style={styles.headerContent}>
            <Text style={styles.roomTitle} numberOfLines={1}>
              {room.name}
            </Text>

            <View style={styles.connectionRow}>
              <View
                style={[
                  styles.connectionIndicator,
                  connectionStatus === "connected" &&
                    styles.connectionConnected,
                  connectionStatus === "reconnecting" &&
                    styles.connectionReconnecting,
                ]}
              />

              <Text style={styles.connectionText}>
                {connectionLabel(connectionStatus)}
              </Text>

              <Text style={styles.headerSeparator}>·</Text>

              <Text style={styles.sessionText}>
                {sessionLabel(session?.status)}
              </Text>
            </View>
          </View>
        </View>

        {/* Main PTT area */}

        <View style={styles.pttArea}>
          <Text style={styles.pttEyebrow}>PUSH-TO-TALK</Text>

          <Pressable
            accessibilityRole="button"
            accessibilityLabel={`Segure para falar no canal ${room.name}`}
            accessibilityHint={"Solte para liberar o direito de fala."}
            disabled={!canRequestFloor}
            onPressIn={handlePressIn}
            onPressOut={handlePressOut}
            style={({ pressed }) => [
              styles.pttButton,
              {
                width: pttSize,
                height: pttSize,
                borderRadius: pttSize / 2,
              },
              hasLocalFloor && styles.pttButtonGranted,
              (!canRequestFloor || floorBusyInAnotherRoom) &&
                styles.pttButtonDisabled,
              pressed && canRequestFloor && styles.pttButtonPressed,
            ]}
          >
            <Text style={[styles.pttMainText, { fontSize: pttSize * 0.22 }]}>
              PTT
            </Text>

            <Text style={styles.pttButtonText}>{pttText}</Text>
          </Pressable>

          <Text style={styles.floorStatus} numberOfLines={2}>
            {floorLabel}
          </Text>

          {actionError && (
            <Text
              style={styles.error}
              numberOfLines={2}
              accessibilityRole="alert"
            >
              {actionError}
            </Text>
          )}
        </View>

        {/* Bottom tabs */}

        <View style={styles.infoSection}>
          <View style={styles.tabBar}>
            <Pressable
              accessibilityRole="button"
              accessibilityState={{
                selected: activeTab === "participants",
              }}
              onPress={() => setActiveTab("participants")}
              style={[
                styles.tab,
                activeTab === "participants" && styles.tabActive,
              ]}
            >
              <Text
                style={[
                  styles.tabText,
                  activeTab === "participants" && styles.tabTextActive,
                ]}
              >
                Participantes ({participants.length})
              </Text>
            </Pressable>

            <Pressable
              accessibilityRole="button"
              accessibilityState={{
                selected: activeTab === "information",
              }}
              onPress={() => setActiveTab("information")}
              style={[
                styles.tab,
                activeTab === "information" && styles.tabActive,
              ]}
            >
              <Text
                style={[
                  styles.tabText,
                  activeTab === "information" && styles.tabTextActive,
                ]}
              >
                Informações
              </Text>
            </Pressable>
          </View>

          <View style={styles.tabContent}>
            {/* Participants tab */}

            {activeTab === "participants" &&
              (participants.length === 0 ? (
                <Text style={styles.emptyText}>
                  Nenhum participante encontrado.
                </Text>
              ) : (
                <>
                  {participants.slice(0, 4).map((participant) => (
                    <View key={participant.id} style={styles.participant}>
                      <View style={styles.participantIndicator} />

                      <Text style={styles.participantName} numberOfLines={1}>
                        {participant.name}
                      </Text>
                    </View>
                  ))}

                  {participants.length > 4 && (
                    <Text style={styles.moreParticipants}>
                      + {participants.length - 4} outros participantes
                    </Text>
                  )}
                </>
              ))}

            {/* Information tab */}

            {activeTab === "information" && (
              <View style={styles.informationContent}>
                <Text style={styles.informationDescription} numberOfLines={2}>
                  {room.description || "Sem descrição para este canal."}
                </Text>

                <View style={styles.informationRow}>
                  <Text style={styles.informationLabel}>Conexão</Text>

                  <Text style={styles.informationValue}>
                    {connectionLabel(connectionStatus)}
                  </Text>
                </View>

                <View style={styles.informationRow}>
                  <Text style={styles.informationLabel}>Sessão</Text>

                  <Text style={styles.informationValue}>
                    {sessionLabel(session?.status)}
                  </Text>
                </View>

                {runtimeError && (
                  <Text style={styles.error} numberOfLines={2}>
                    {runtimeError}
                  </Text>
                )}
              </View>
            )}
          </View>
        </View>
      </View>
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

  screen: {
    flex: 1,
    paddingHorizontal: 18,
    paddingTop: 8,
    paddingBottom: 8,
  },

  center: {
    flex: 1,
    alignItems: "center",
    justifyContent: "center",
    padding: 24,
    gap: 14,
  },

  header: {
    minHeight: 52,
    flexDirection: "row",
    alignItems: "center",
    gap: 12,
  },

  backButton: {
    width: 38,
    height: 42,
    alignItems: "center",
    justifyContent: "center",
    borderRadius: 10,
    backgroundColor: "#111C2E",
  },

  backButtonText: {
    color: "#60A5FA",
    fontSize: 34,
    lineHeight: 38,
    fontWeight: "400",
  },

  headerContent: {
    flex: 1,
    minWidth: 0,
    gap: 5,
  },

  roomTitle: {
    color: "#F8FAFC",
    fontSize: 19,
    fontWeight: "700",
  },

  connectionRow: {
    flexDirection: "row",
    alignItems: "center",
    gap: 6,
  },

  connectionIndicator: {
    width: 7,
    height: 7,
    borderRadius: 4,
    backgroundColor: "#64748B",
  },

  connectionConnected: {
    backgroundColor: "#22C55E",
  },

  connectionReconnecting: {
    backgroundColor: "#F59E0B",
  },

  connectionText: {
    color: "#94A3B8",
    fontSize: 10,
  },

  headerSeparator: {
    color: "#475569",
    fontSize: 12,
  },

  sessionText: {
    flexShrink: 1,
    color: "#64748B",
    fontSize: 10,
  },

  pttArea: {
    flex: 1,
    alignItems: "center",
    justifyContent: "center",
    minHeight: 0,
  },

  pttEyebrow: {
    marginBottom: 14,
    color: "#64748B",
    fontSize: 11,
    fontWeight: "800",
    letterSpacing: 2,
  },

  pttButton: {
    alignItems: "center",
    justifyContent: "center",
    backgroundColor: "#1D4ED8",
    borderWidth: 8,
    borderColor: "#1E40AF",
  },

  pttButtonGranted: {
    backgroundColor: "#B45309",
    borderColor: "#92400E",
  },

  pttButtonDisabled: {
    backgroundColor: "#334155",
    borderColor: "#1E293B",
    opacity: 0.65,
  },

  pttButtonPressed: {
    transform: [{ scale: 0.96 }],
  },

  pttMainText: {
    color: "#FFFFFF",
    fontWeight: "900",
  },

  pttButtonText: {
    marginTop: 5,
    paddingHorizontal: 8,
    color: "#FFFFFF",
    fontSize: 9,
    fontWeight: "800",
    textAlign: "center",
  },

  floorStatus: {
    maxWidth: "90%",
    marginTop: 14,
    color: "#94A3B8",
    fontSize: 12,
    lineHeight: 17,
    textAlign: "center",
  },

  infoSection: {
    height: 186,
    flexShrink: 0,
  },

  tabBar: {
    height: 42,
    flexDirection: "row",
    borderBottomWidth: 1,
    borderBottomColor: "#23344D",
    gap: 8,
  },

  tab: {
    flex: 1,
    alignItems: "center",
    justifyContent: "center",
    borderBottomWidth: 2,
    borderBottomColor: "transparent",
  },

  tabActive: {
    borderBottomColor: "#3B82F6",
  },

  tabText: {
    color: "#64748B",
    fontSize: 12,
    fontWeight: "600",
  },

  tabTextActive: {
    color: "#60A5FA",
  },

  tabContent: {
    flex: 1,
    paddingHorizontal: 10,
    paddingTop: 10,
    justifyContent: "flex-start",
    gap: 7,
  },

  participant: {
    minHeight: 20,
    flexDirection: "row",
    alignItems: "center",
    gap: 9,
  },

  participantIndicator: {
    width: 7,
    height: 7,
    borderRadius: 4,
    backgroundColor: "#22C55E",
  },

  participantName: {
    flex: 1,
    color: "#CBD5E1",
    fontSize: 12,
  },

  moreParticipants: {
    color: "#64748B",
    fontSize: 10,
  },

  emptyText: {
    marginTop: 8,
    color: "#64748B",
    fontSize: 12,
  },

  informationContent: {
    gap: 7,
  },

  informationDescription: {
    color: "#94A3B8",
    fontSize: 11,
    lineHeight: 16,
    marginBottom: 2,
  },

  informationRow: {
    flexDirection: "row",
    justifyContent: "space-between",
    alignItems: "center",
  },

  informationLabel: {
    color: "#64748B",
    fontSize: 11,
  },

  informationValue: {
    color: "#CBD5E1",
    fontSize: 11,
  },

  secondaryText: {
    color: "#94A3B8",
    fontSize: 13,
    textAlign: "center",
  },

  backLink: {
    marginTop: 10,
    color: "#60A5FA",
    fontSize: 14,
    fontWeight: "600",
  },

  title: {
    color: "#F8FAFC",
    fontSize: 22,
    fontWeight: "700",
  },

  error: {
    marginTop: 5,
    color: "#FCA5A5",
    fontSize: 11,
    lineHeight: 15,
    textAlign: "center",
  },
});
