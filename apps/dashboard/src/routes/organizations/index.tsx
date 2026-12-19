import { createFileRoute } from "@tanstack/react-router";

import { OrganizationsPage } from "#/features/organizations/pages/organizations";

export const Route = createFileRoute("/organizations/")({
  component: OrganizationsPage,
});
