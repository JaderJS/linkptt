import { useEffect, useMemo, useState } from "react";
import {
  ActivityIndicator,
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  View,
} from "react-native";
import { Link, useLocalSearchParams } from "expo-router";
import { SafeAreaView } from "react-native-safe-area-context";

import { useMobileRuntime } from "@/lib/mobile-runtime-provider";

function describeError(cause: unknown): string {
  return cause instanceof Error
    ? cause.message
    : "Ocorreu uma falha no controle do PTT.";
}

export default function RoomScreen() {
  const { id } = useLocalSearchParams<{ id: string }>();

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

  const [actionError, setActionError] = useState<string | null>(null);

  const room = rooms.find((item) => item.id === id);

  const session = roomSessions.find((item) => item.roomId === id);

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
      return "O direito de fala está em uso em outra sala.";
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

  const participantNames = useMemo(() => {
    if (session?.participantDetails?.length) {
      return session.participantDetails.map(
        (participant) => participant.displayName || participant.participantId,
      );
    }

    return session?.participants ?? room?.participants ?? [];
  }, [session, room]);

  useEffect(() => {
    if (hasLocalFloor) {
      setActionError(null);
    }
  }, [hasLocalFloor]);

  function handlePressIn() {
    if (!canRequestFloor) return;

    setActionError(null);

    void requestFloor(id).catch((cause) => {
      setActionError(describeError(cause));
    });
  }

  function handlePressOut() {
    void releaseFloor(id).catch((cause) => {
      setActionError(describeError(cause));
    });
  }

  if (backendStatus === "checking") {
    return (
      <SafeAreaView style={styles.safeArea}>
        <View style={styles.center}>
          <ActivityIndicator color="#60A5FA" />
          <Text style={styles.description}>Carregando canal...</Text>
        </View>
      </SafeAreaView>
    );
  }

  if (backendError) {
    return (
      <SafeAreaView style={styles.safeArea}>
        <View style={styles.container}>
          <Text style={styles.error}>{backendError}</Text>

          <Link href="/" style={styles.backLink}>
            <Text>Voltar</Text>
          </Link>
        </View>
      </SafeAreaView>
    );
  }

  if (!room) {
    return (
      <SafeAreaView style={styles.safeArea}>
        <View style={styles.container}>
          <Text style={styles.title}>Canal não encontrado</Text>

          <Text style={styles.description}>
            Este canal não está disponível na lista de salas autorizadas.
          </Text>

          <Link href="/" style={styles.backLink}>
            <Text>Voltar aos canais</Text>
          </Link>
        </View>
      </SafeAreaView>
    );
  }

  const pttText = floorBusyInAnotherRoom
    ? "OUTRO CANAL EM USO"
    : isRequesting
      ? "SOLICITANDO..."
      : isReleasing
        ? "LIBERANDO..."
        : hasLocalFloor
          ? "PISO CONCEDIDO"
          : "PRESSIONE PARA FALAR";

  return (
    <SafeAreaView style={styles.safeArea}>
      <ScrollView contentContainerStyle={styles.container}>
        <Link href="/" style={styles.backLink}>
          <Text>← Todos os canais</Text>
        </Link>

        <Text style={styles.eyebrow}>CANAL LINKPTT</Text>

        <Text style={styles.title}>{room.name}</Text>

        <Text style={styles.description}>
          {room.description || "Sem descrição"}
        </Text>

        <View style={styles.connectionPanel}>
          <View
            style={[
              styles.connectionIndicator,
              connectionStatus === "connected" && styles.connectionConnected,
            ]}
          />

          <Text style={styles.connectionText}>
            {connectionStatus === "connected"
              ? "Conectado"
              : connectionStatus === "reconnecting"
                ? "Reconectando..."
                : "Desconectado"}
          </Text>

          <Text style={styles.sessionText}>
            {session?.status === "joined"
              ? "Participando do canal"
              : "Aguardando entrada no canal"}
          </Text>
        </View>

        <View style={styles.pttSection}>
          <Text style={styles.sectionTitle}>Push-to-Talk</Text>

          <Pressable
            accessibilityRole="button"
            accessibilityLabel={`Segure para falar no canal ${room.name}`}
            accessibilityHint="Solte para liberar o direito de fala."
            disabled={!canRequestFloor}
            onPressIn={handlePressIn}
            onPressOut={handlePressOut}
            style={({ pressed }) => [
              styles.pttButton,
              hasLocalFloor && styles.pttButtonGranted,
              (floorBusyInAnotherRoom || !canRequestFloor) &&
                styles.pttButtonDisabled,
              pressed && canRequestFloor && styles.pttButtonPressed,
            ]}
          >
            <Text style={styles.pttMainText}>PTT</Text>
            <Text style={styles.pttButtonText}>{pttText}</Text>
          </Pressable>

          <Text style={styles.floorStatus}>{floorLabel}</Text>

          {actionError && <Text style={styles.error}>{actionError}</Text>}

          {runtimeError && <Text style={styles.error}>{runtimeError}</Text>}
        </View>

        <View style={styles.participantsPanel}>
          <Text style={styles.sectionTitle}>
            Participantes ({participantNames.length})
          </Text>

          {participantNames.length === 0 ? (
            <Text style={styles.description}>
              Nenhum participante encontrado.
            </Text>
          ) : (
            participantNames.map((participant, index) => (
              <View
                key={`${participant}-${
                  // biome-ignore lint/suspicious/noArrayIndexKey: <explanation>
                  index
                }`}
                style={styles.participant}
              >
                <View style={styles.participantIndicator} />
                <Text style={styles.participantName}>{participant}</Text>
              </View>
            ))
          )}
        </View>
      </ScrollView>
    </SafeAreaView>
  );
}

const styles = StyleSheet.create({
  safeArea: {
    flex: 1,
    backgroundColor: "#0B1220",
  },

  container: {
    flexGrow: 1,
    padding: 24,
  },

  center: {
    flex: 1,
    alignItems: "center",
    justifyContent: "center",
    gap: 12,
  },

  backLink: {
    color: "#60A5FA",
    fontSize: 14,
    fontWeight: "600",
    marginBottom: 26,
  },

  eyebrow: {
    color: "#64748B",
    fontSize: 11,
    fontWeight: "700",
    letterSpacing: 2,
  },

  title: {
    marginTop: 8,
    color: "#F8FAFC",
    fontSize: 30,
    fontWeight: "700",
  },

  description: {
    marginTop: 8,
    color: "#94A3B8",
    fontSize: 14,
    lineHeight: 21,
  },

  connectionPanel: {
    flexDirection: "row",
    alignItems: "center",
    flexWrap: "wrap",
    marginTop: 24,
    padding: 14,
    borderRadius: 12,
    backgroundColor: "#111C2E",
    borderWidth: 1,
    borderColor: "#23344D",
    gap: 10,
  },

  connectionIndicator: {
    width: 9,
    height: 9,
    borderRadius: 5,
    backgroundColor: "#64748B",
  },

  connectionConnected: {
    backgroundColor: "#22C55E",
  },

  connectionText: {
    color: "#E2E8F0",
    fontSize: 13,
    fontWeight: "600",
  },

  sessionText: {
    width: "100%",
    color: "#94A3B8",
    fontSize: 12,
  },

  pttSection: {
    alignItems: "center",
    marginTop: 38,
    padding: 20,
    borderRadius: 18,
    backgroundColor: "#111C2E",
    borderWidth: 1,
    borderColor: "#23344D",
  },

  sectionTitle: {
    alignSelf: "flex-start",
    color: "#F8FAFC",
    fontSize: 17,
    fontWeight: "700",
  },

  pttButton: {
    width: 220,
    height: 220,
    marginTop: 28,
    borderRadius: 110,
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
    fontSize: 48,
    fontWeight: "900",
  },

  pttButtonText: {
    marginTop: 6,
    color: "#FFFFFF",
    fontSize: 11,
    fontWeight: "800",
    textAlign: "center",
  },

  floorStatus: {
    marginTop: 22,
    color: "#94A3B8",
    fontSize: 13,
    lineHeight: 20,
    textAlign: "center",
  },

  participantsPanel: {
    marginTop: 28,
    padding: 18,
    borderRadius: 14,
    backgroundColor: "#111C2E",
    borderWidth: 1,
    borderColor: "#23344D",
    gap: 14,
  },

  participant: {
    flexDirection: "row",
    alignItems: "center",
    gap: 10,
  },

  participantIndicator: {
    width: 8,
    height: 8,
    borderRadius: 4,
    backgroundColor: "#22C55E",
  },

  participantName: {
    color: "#CBD5E1",
    fontSize: 13,
  },

  error: {
    marginTop: 16,
    color: "#FCA5A5",
    fontSize: 13,
    lineHeight: 19,
  },
});
