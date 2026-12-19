import { createFileRoute } from "@tanstack/react-router";
import { Activity } from "lucide-react";

import { FeaturePlaceholder } from "@/features/shared/feature.placeholder";

export const Route = createFileRoute("/monitoring")({
  component: MonitoringPage,
});

function MonitoringPage() {
  return (
    <FeaturePlaceholder
      title="Monitoramento"
      description="Acompanhe conexões, transmissões e indicadores operacionais."
      icon={Activity}
    />
  );
}
