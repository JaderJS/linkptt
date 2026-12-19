import { ParticipantsPage } from "#/features/participants/pages/participants";
import { createFileRoute } from "@tanstack/react-router";

export const Route = createFileRoute("/participants")({
  component: ParticipantsPage,
});
