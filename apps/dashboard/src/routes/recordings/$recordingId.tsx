
import { createFileRoute } from '@tanstack/react-router'

import { RecordingDetailsPage } from '#/features/recordings/pages/recording.details'

export const Route = createFileRoute('/recordings/$recordingId')({
  component: RecordingDetailsRoute,
})

function RecordingDetailsRoute() {
  const { recordingId } = Route.useParams()

  return (
    <RecordingDetailsPage recordingId={recordingId} />
  )
}
