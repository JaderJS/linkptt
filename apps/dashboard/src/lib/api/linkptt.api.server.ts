const REQUEST_TIMEOUT_MS = 8_000

type ApiErrorResponse = {
  error?: string
}

function getApiBaseUrl(): string {
  const value = process.env.LINKPTT_API_BASE_URL?.trim()

  if (!value) {
    throw new Error(
      'LINKPTT_API_BASE_URL não foi configurada.',
    )
  }

  let url: URL

  try {
    url = new URL(value)
  } catch {
    throw new Error(
      'LINKPTT_API_BASE_URL possui uma URL inválida.',
    )
  }

  if (!['http:', 'https:'].includes(url.protocol)) {
    throw new Error(
      'LINKPTT_API_BASE_URL deve utilizar HTTP ou HTTPS.',
    )
  }

  return value.replace(/\/+$/, '')
}

function getApiErrorMessage(
  status: number,
  code?: string,
): string {
  switch (code) {
    case 'room_not_found':
      return 'A sala solicitada não foi encontrada.'

    case 'room_not_empty':
      return 'Não é possível encerrar uma sala que possui participantes.'

    case 'invalid_request':
      return 'A solicitação enviada para o servidor é inválida.'

    case 'request_timeout':
      return 'A solicitação expirou no servidor.'

    default:
      return `Erro na API LinkPTT (HTTP ${status}).`
  }
}

async function request<T>(
  path: string,
  init: RequestInit = {},
): Promise<T> {
  const baseUrl = getApiBaseUrl()
  const url = new URL(
    path.replace(/^\/+/, ''),
    `${baseUrl}/`,
  )

  const headers = new Headers(init.headers)
  headers.set('Accept', 'application/json')

  const hasBody = init.body !== undefined && init.body !== null

  if (hasBody && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json')
  }

  let response: Response

  try {
    response = await fetch(url, {
      ...init,
      headers,
      cache: 'no-store',
      signal: AbortSignal.timeout(REQUEST_TIMEOUT_MS),
    })
  } catch (error) {
    if (error instanceof Error && error.name === 'TimeoutError') {
      throw new Error('Tempo limite excedido ao acessar o servidor LinkPTT.')
    }

    throw new Error(
      `Não foi possível conectar à API LinkPTT em ${baseUrl}. Verifique se o servidor está ativo.`,
    )
  }

  if (response.status === 204) {
    return undefined as T
  }

  const responseText = await response.text()

  let payload: unknown

  if (responseText) {
    try {
      payload = JSON.parse(responseText)
    } catch {
      throw new Error(
        `A API LinkPTT retornou uma resposta inválida (HTTP ${response.status}).`,
      )
    }
  }

  if (!response.ok) {
    const errorPayload = payload as ApiErrorResponse | undefined

    throw new Error(
      getApiErrorMessage(
        response.status,
        errorPayload?.error,
      ),
    )
  }

  return payload as T
}

export function getHealthFromApi() {
  return request<import('@/lib/api/linkptt.types.ts').HealthResponse>(
    '/health',
  )
}

export function getRoomsFromApi() {
  return request<import('@/lib/api/linkptt.types.ts').RoomResponse[]>(
    '/api/v1/rooms',
  )
}

export function createRoomInApi() {
  return request<import('@/lib/api/linkptt.types.ts').CreateRoomResponse>(
    '/api/v1/rooms',
    {
      method: 'POST',
    },
  )
}

export function closeRoomInApi(roomId: string) {
  return request<void>(
    `/api/v1/rooms/${encodeURIComponent(roomId)}`,
    {
      method: 'DELETE',
    },
  )
}