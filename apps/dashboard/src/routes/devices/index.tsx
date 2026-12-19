import { createFileRoute } from "@tanstack/react-router";

import { DevicesPage } from "#/features/devices/pages/devices";

export const Route = createFileRoute("/devices/")({
  component: DevicesPage,
});
