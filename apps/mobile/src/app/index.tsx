import { SafeAreaView } from "react-native-safe-area-context";
import { StyleSheet, Text, View } from "react-native";

export default function HomeScreen() {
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

          <Text style={styles.description}>
            Estamos preparando uma nova experiência de comunicação para
            dispositivos móveis.
          </Text>

          <View style={styles.status}>
            <View style={styles.statusIndicator} />

            <Text style={styles.statusText}>Aplicativo em desenvolvimento</Text>
          </View>
        </View>

        <Text style={styles.footer}>Comunicação sem limites.</Text>
      </View>
    </SafeAreaView>
  );
}

const styles = StyleSheet.create({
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
    marginTop: 48,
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
  status: {
    flexDirection: "row",
    alignItems: "center",
    marginTop: 24,
    gap: 9,
  },
  statusIndicator: {
    width: 8,
    height: 8,
    borderRadius: 4,
    backgroundColor: "#22C55E",
  },
  statusText: {
    color: "#CBD5E1",
    fontSize: 12,
  },
  footer: {
    marginTop: 34,
    color: "#64748B",
    fontSize: 12,
  },
});
