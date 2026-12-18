import { createFileRoute } from '@tanstack/react-router'

import { OrganizationDetailsPage } from '#/features/organizations/pages/organization.details'

export const Route = createFileRoute('/organizations/$organizationId')({
  component: OrganizationDetailsRoute,
})

function OrganizationDetailsRoute() {
  const { organizationId } = Route.useParams()

  return (
    <OrganizationDetailsPage
      organizationId={organizationId}
    />
  )
}