
import { createFileRoute } from '@tanstack/react-router'

import { proxyRecordingAudioFromApi } from '#/lib/api/linkptt.api.server'

export const Route = createFileRoute(
  '/api/recordings/$recordingId/audio',
)({
  server: {
    handlers: {
      GET: async ({ request, params }) => {
        const recordingId = params.recordingId.trim()

        if (!recordingId || recordingId.length > 128) {
          return Response.json(
            { error: 'invalid_recording_id' },
            {
              status: 400,
              headers: {
                'Cache-Control': 'private, no-store',
              },
            },
          )
        }

        return proxyRecordingAudioFromApi(
          recordingId,
          request,
        )
      },
    },
  },
})
