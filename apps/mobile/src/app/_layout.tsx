import { Stack } from "expo-router";
import { StatusBar } from "expo-status-bar";

import { MobileRuntimeProvider } from "@/lib/mobile-runtime-provider";

export default function RootLayout() {
  return (
    <MobileRuntimeProvider>
      <Stack screenOptions={{ headerShown: false }} />
      <StatusBar style="light" />
    </MobileRuntimeProvider>
  );
}
