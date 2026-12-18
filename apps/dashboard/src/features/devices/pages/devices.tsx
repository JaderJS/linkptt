import { useEffect, useState, type FormEvent } from 'react'
import {
  AlertCircle,
  Check,
  Copy,
  KeyRound,
  LoaderCircle,
  Plus,
  RefreshCw,
  ShieldAlert,
  Trash2,
} from 'lucide-react'

import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'

import { KEYS } from '#/core/keys'
import { getCurrentDashboardUser } from '#/lib/auth.functions'
import type {
  AccessTokenListItem,
  CreateAccessTokenResponse,
} from '#/lib/api/linkptt.types'

import { useRoomsQuery } from '#/features/rooms/hooks/use.rooms'
import {
  useAccessTokensQuery,
  useCreateAccessTokenMutation,
  useRevokeAccessTokenMutation,
} from '../hooks/use.access-tokens'

import { useQuery } from '@tanstack/react-query'

function ErrorMessage({ message }: { message: string }) {
  return (
    <div
      role="alert"
      className="flex items-start gap-2 rounded-md border border-destructive/30 bg-destructive/5 p-3 text-sm text-destructive"
    >
      <AlertCircle className="mt-0.5 size-4 shrink-0" />
      <span>{message}</span>
    </div>
  )
}

function formatDate(value?: string) {
  if (!value) return '—'

  const date = new Date(value)

  if (!Number.isFinite(date.getTime())) return '—'

  return new Intl.DateTimeFormat('pt-BR', {
    dateStyle: 'short',
    timeStyle: 'short',
  }).format(date)
}

function TokenStatus({
  token,
}: {
  token: AccessTokenListItem
}) {
  if (token.revoked_at) {
    return <Badge variant="outline">Revogado</Badge>
  }

  if (!token.active && token.expires_at) {
    return <Badge variant="outline">Expirado</Badge>
  }

  if (token.active) {
    return <Badge variant="secondary">Ativo</Badge>
  }

  return <Badge variant="outline">Inativo</Badge>
}

function IssuedToken({
  token,
  onDismiss,
}: {
  token: CreateAccessTokenResponse
  onDismiss: () => void
}) {
  const [copied, setCopied] = useState(false)
  const [copyError, setCopyError] = useState(false)

  async function handleCopy() {
    try {
      await navigator.clipboard.writeText(token.token)
      setCopied(true)
      setCopyError(false)
    } catch {
      setCopied(false)
      setCopyError(true)
    }
  }

  return (
    <Card className="border-amber-500/40">
      <CardHeader>
        <div className="flex items-center gap-2">
          <ShieldAlert className="size-5 text-amber-500" />
          <CardTitle>Credencial criada</CardTitle>
        </div>

        <CardDescription>
          Copie e guarde esta credencial agora. O segredo completo
          não será exibido novamente.
        </CardDescription>
      </CardHeader>

      <CardContent className="flex flex-col gap-4">
        <div className="rounded-md border bg-muted/40 p-3">
          <p className="mb-2 text-xs font-medium text-muted-foreground">
            Segredo do dispositivo
          </p>

          <code className="block break-all select-all font-mono text-sm">
            {token.token}
          </code>
        </div>

        {copyError && (
          <p className="text-sm text-destructive">
            Não foi possível copiar automaticamente. Selecione o
            segredo acima e copie manualmente.
          </p>
        )}

        <div className="flex flex-wrap gap-2">
          <Button onClick={handleCopy}>
            {copied ? (
              <Check className="size-4" />
            ) : (
              <Copy className="size-4" />
            )}
            {copied ? 'Copiado' : 'Copiar credencial'}
          </Button>

          <Button variant="outline" onClick={onDismiss}>
            Já guardei, fechar
          </Button>
        </div>
      </CardContent>
    </Card>
  )
}

export function DevicesPage() {
  const dashboardUserQuery = useQuery({
    queryKey: KEYS.auth.currentUser,
    queryFn: () => getCurrentDashboardUser(),
    staleTime: 30_000,
  })

  const roomsQuery = useRoomsQuery()

  const [searchUserId, setSearchUserId] = useState('')
  const [selectedUserId, setSelectedUserId] = useState('')

  const [deviceName, setDeviceName] = useState('')
  const [selectedRoomIds, setSelectedRoomIds] = useState<string[]>([])
  const [expiresAt, setExpiresAt] = useState('')
  const [formError, setFormError] = useState('')

  const [issuedToken, setIssuedToken] =
    useState<CreateAccessTokenResponse | null>(null)

  const [tokenToRevoke, setTokenToRevoke] =
    useState<AccessTokenListItem | null>(null)

  const tokensQuery = useAccessTokensQuery(selectedUserId)

  const createMutation = useCreateAccessTokenMutation()
  const revokeMutation = useRevokeAccessTokenMutation()

  useEffect(() => {
    const currentUserId = dashboardUserQuery.data?.sub

    if (currentUserId && !searchUserId && !selectedUserId) {
      setSearchUserId(currentUserId)
      setSelectedUserId(currentUserId)
    }
  }, [
    dashboardUserQuery.data?.sub,
    searchUserId,
    selectedUserId,
  ])

  const tokens = tokensQuery.data?.tokens ?? []
  const activeTokens = tokens.filter((token) => token.active)
  const inactiveTokens = tokens.filter((token) => !token.active)

  const availableRooms = (roomsQuery.data ?? []).filter(
    (room) => room.status !== 'archived',
  )

  function handleSearch(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()

    const userId = searchUserId.trim()

    if (!userId) return

    setSelectedUserId(userId)
    setIssuedToken(null)
    setSelectedRoomIds([])
    setFormError('')
  }

  function toggleRoom(roomId: string, checked: boolean) {
    setSelectedRoomIds((current) => {
      if (checked) {
        return current.includes(roomId)
          ? current
          : [...current, roomId]
      }

      return current.filter((id) => id !== roomId)
    })
  }

  function handleCreate(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setFormError('')

    if (!selectedUserId) {
      setFormError('Consulte um usuário antes de criar a credencial.')
      return
    }

    if (!deviceName.trim()) {
      setFormError('Informe um nome para o dispositivo.')
      return
    }

    if (selectedRoomIds.length === 0) {
      setFormError('Selecione pelo menos uma sala.')
      return
    }

    let expiration: string | undefined

    if (expiresAt) {
      const date = new Date(expiresAt)

      if (
        !Number.isFinite(date.getTime()) ||
        date.getTime() <= Date.now()
      ) {
        setFormError('A data de expiração precisa estar no futuro.')
        return
      }

      expiration = date.toISOString()
    }

    createMutation.mutate(
      {
        userId: selectedUserId,
        name: deviceName.trim(),
        roomIds: selectedRoomIds,
        ...(expiration ? { expiresAt: expiration } : {}),
      },
      {
        onSuccess: (result) => {
          setIssuedToken(result)
          setDeviceName('')
          setSelectedRoomIds([])
          setExpiresAt('')
        },
      },
    )
  }

  function handleRevoke() {
    if (!tokenToRevoke || !selectedUserId) return

    revokeMutation.mutate(
      {
        tokenId: tokenToRevoke.id,
        userId: selectedUserId,
      },
      {
        onSuccess: () => {
          setTokenToRevoke(null)
        },
      },
    )
  }

  return (
    <div className="flex flex-col gap-6">
      <section className="flex flex-col gap-1">
        <p className="text-sm text-muted-foreground">
          LINKPTT / ADMINISTRAÇÃO
        </p>

        <h2 className="text-2xl font-semibold tracking-tight">
          Dispositivos
        </h2>

        <p className="text-sm text-muted-foreground">
          Gerencie as credenciais dos terminais e suas permissões de sala.
        </p>
      </section>

      <Card>
        <CardHeader>
          <CardTitle>Consultar usuário</CardTitle>
          <CardDescription>
            Informe o identificador da conta Fieldlink Identity (sub).
            Sua própria conta será preenchida inicialmente.
          </CardDescription>
        </CardHeader>

        <CardContent>
          <form
            onSubmit={handleSearch}
            className="flex flex-col gap-3 sm:flex-row"
          >
            <Input
              value={searchUserId}
              onChange={(event) => setSearchUserId(event.target.value)}
              placeholder="Identificador do usuário"
              maxLength={128}
              required
              className="flex-1"
            />

            <Button
              type="submit"
              disabled={!searchUserId.trim() || tokensQuery.isFetching}
            >
              {tokensQuery.isFetching ? (
                <LoaderCircle className="size-4 animate-spin" />
              ) : (
                <RefreshCw className="size-4" />
              )}
              Consultar credenciais
            </Button>
          </form>
        </CardContent>
      </Card>

      {tokensQuery.isError && selectedUserId && (
        <ErrorMessage message={tokensQuery.error.message} />
      )}

      {roomsQuery.isError && (
        <ErrorMessage message={roomsQuery.error.message} />
      )}

      {createMutation.isError && (
        <ErrorMessage message={createMutation.error.message} />
      )}

      {revokeMutation.isError && (
        <ErrorMessage message={revokeMutation.error.message} />
      )}

      {issuedToken && (
        <IssuedToken
          token={issuedToken}
          onDismiss={() => setIssuedToken(null)}
        />
      )}

      {selectedUserId && (
        <>
          <section className="grid gap-4 sm:grid-cols-3">
            <Card>
              <CardHeader className="flex flex-row items-center justify-between pb-2">
                <CardDescription>Total de credenciais</CardDescription>
                <KeyRound className="size-4 text-muted-foreground" />
              </CardHeader>

              <CardContent>
                {tokensQuery.isPending ? (
                  <Skeleton className="h-8 w-12" />
                ) : (
                  <div className="text-2xl font-semibold tabular-nums">
                    {tokens.length}
                  </div>
                )}
              </CardContent>
            </Card>

            <Card>
              <CardHeader className="pb-2">
                <CardDescription>Ativas</CardDescription>
              </CardHeader>

              <CardContent>
                <div className="text-2xl font-semibold tabular-nums">
                  {activeTokens.length}
                </div>
              </CardContent>
            </Card>

            <Card>
              <CardHeader className="pb-2">
                <CardDescription>Inativas ou revogadas</CardDescription>
              </CardHeader>

              <CardContent>
                <div className="text-2xl font-semibold tabular-nums">
                  {inactiveTokens.length}
                </div>
              </CardContent>
            </Card>
          </section>

          <Card>
            <CardHeader>
              <CardTitle>Emitir credencial de dispositivo</CardTitle>
              <CardDescription>
                A credencial será vinculada ao usuário consultado e
                somente poderá acessar as salas selecionadas.
              </CardDescription>
            </CardHeader>

            <CardContent>
              <form onSubmit={handleCreate} className="flex flex-col gap-5">
                <div className="flex flex-col gap-2">
                  <label className="text-sm font-medium">
                    Usuário
                  </label>

                  <Input value={selectedUserId} disabled />
                </div>

                <div className="flex flex-col gap-2">
                  <label
                    htmlFor="device-name"
                    className="text-sm font-medium"
                  >
                    Nome do dispositivo
                  </label>

                  <Input
                    id="device-name"
                    value={deviceName}
                    onChange={(event) => setDeviceName(event.target.value)}
                    placeholder="Ex.: Terminal da recepção"
                    maxLength={120}
                    required
                    disabled={createMutation.isPending}
                  />
                </div>

                <div className="flex flex-col gap-2">
                  <div>
                    <p className="text-sm font-medium">
                      Salas autorizadas
                    </p>

                    <p className="text-xs text-muted-foreground">
                      Selecione ao menos uma sala. Salas arquivadas não
                      podem receber novas credenciais.
                    </p>
                  </div>

                  {roomsQuery.isPending ? (
                    <div className="flex flex-col gap-2">
                      <Skeleton className="h-12 w-full" />
                      <Skeleton className="h-12 w-full" />
                    </div>
                  ) : availableRooms.length === 0 ? (
                    <p className="rounded-md border p-4 text-sm text-muted-foreground">
                      Nenhuma sala disponível.
                    </p>
                  ) : (
                    <div className="grid gap-2 sm:grid-cols-2">
                      {availableRooms.map((room) => (
                        <label
                          key={room.id}
                          className="flex cursor-pointer items-start gap-3 rounded-md border p-3 hover:bg-accent/40"
                        >
                          <input
                            type="checkbox"
                            checked={selectedRoomIds.includes(room.id)}
                            onChange={(event) =>
                              toggleRoom(room.id, event.target.checked)
                            }
                            disabled={createMutation.isPending}
                            className="mt-1 size-4 accent-primary"
                          />

                          <span className="flex min-w-0 flex-1 flex-col gap-1">
                            <span className="text-sm font-medium">
                              {room.name || room.id}
                            </span>

                            <span className="break-all font-mono text-xs text-muted-foreground">
                              {room.id}
                            </span>

                            <span className="text-xs text-muted-foreground">
                              {room.status === 'open' ? 'Aberta' : 'Encerrada'}
                            </span>
                          </span>
                        </label>
                      ))}
                    </div>
                  )}
                </div>

                <div className="flex flex-col gap-2">
                  <label
                    htmlFor="device-expiration"
                    className="text-sm font-medium"
                  >
                    Expiração (opcional)
                  </label>

                  <Input
                    id="device-expiration"
                    type="datetime-local"
                    value={expiresAt}
                    onChange={(event) => setExpiresAt(event.target.value)}
                    disabled={createMutation.isPending}
                  />

                  <p className="text-xs text-muted-foreground">
                    Deixe vazio para uma credencial sem data de expiração.
                  </p>
                </div>

                {formError && <ErrorMessage message={formError} />}

                <Button
                  type="submit"
                  className="w-fit"
                  disabled={
                    createMutation.isPending ||
                    roomsQuery.isPending ||
                    availableRooms.length === 0
                  }
                >
                  {createMutation.isPending ? (
                    <LoaderCircle className="size-4 animate-spin" />
                  ) : (
                    <Plus className="size-4" />
                  )}
                  Emitir credencial
                </Button>
              </form>
            </CardContent>
          </Card>

          <Card>
            <CardHeader>
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div>
                  <CardTitle>Credenciais cadastradas</CardTitle>
                  <CardDescription>
                    Lista de credenciais vinculadas ao usuário selecionado.
                  </CardDescription>
                </div>

                <Button
                  variant="outline"
                  size="icon"
                  aria-label="Atualizar credenciais"
                  onClick={() => tokensQuery.refetch()}
                  disabled={tokensQuery.isFetching}
                >
                  <RefreshCw
                    className={
                      tokensQuery.isFetching
                        ? 'size-4 animate-spin'
                        : 'size-4'
                    }
                  />
                </Button>
              </div>
            </CardHeader>

            <CardContent>
              {tokensQuery.isPending ? (
                <div className="flex flex-col gap-3">
                  <Skeleton className="h-10 w-full" />
                  <Skeleton className="h-12 w-full" />
                  <Skeleton className="h-12 w-full" />
                </div>
              ) : tokens.length === 0 ? (
                <div className="flex min-h-40 flex-col items-center justify-center gap-2 text-center">
                  <KeyRound className="size-8 text-muted-foreground" />

                  <p className="font-medium">
                    Nenhuma credencial encontrada
                  </p>

                  <p className="text-sm text-muted-foreground">
                    Emita uma credencial para conectar um terminal.
                  </p>
                </div>
              ) : (
                <div className="overflow-x-auto">
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead>Dispositivo</TableHead>
                        <TableHead>Salas</TableHead>
                        <TableHead>Criado em</TableHead>
                        <TableHead>Último uso</TableHead>
                        <TableHead>Expiração</TableHead>
                        <TableHead>Status</TableHead>
                        <TableHead className="text-right">
                          Ações
                        </TableHead>
                      </TableRow>
                    </TableHeader>

                    <TableBody>
                      {tokens.map((token) => (
                        <TableRow key={token.id}>
                          <TableCell>
                            <div className="flex flex-col gap-1">
                              <span className="font-medium">
                                {token.name}
                              </span>

                              <span className="font-mono text-xs text-muted-foreground">
                                {token.token_prefix}…
                              </span>

                              <span className="break-all font-mono text-[10px] text-muted-foreground">
                                {token.id}
                              </span>
                            </div>
                          </TableCell>

                          <TableCell>
                            <span className="text-sm">
                              {token.room_ids.length}
                            </span>

                            <span className="mt-1 block max-w-48 break-all text-xs text-muted-foreground">
                              {token.room_ids.join(', ')}
                            </span>
                          </TableCell>

                          <TableCell className="text-sm">
                            {formatDate(token.created_at)}
                          </TableCell>

                          <TableCell className="text-sm">
                            {formatDate(token.last_used_at)}
                          </TableCell>

                          <TableCell className="text-sm">
                            {token.expires_at
                              ? formatDate(token.expires_at)
                              : 'Sem expiração'}
                          </TableCell>

                          <TableCell>
                            <TokenStatus token={token} />
                          </TableCell>

                          <TableCell className="text-right">
                            <Button
                              size="sm"
                              variant="destructive"
                              disabled={
                                !token.active ||
                                revokeMutation.isPending
                              }
                              onClick={() => setTokenToRevoke(token)}
                            >
                              <Trash2 className="size-3" />
                              Revogar
                            </Button>
                          </TableCell>
                        </TableRow>
                      ))}
                    </TableBody>
                  </Table>
                </div>
              )}
            </CardContent>
          </Card>
        </>
      )}

      <AlertDialog
        open={tokenToRevoke !== null}
        onOpenChange={(open) => {
          if (!open && !revokeMutation.isPending) {
            setTokenToRevoke(null)
          }
        }}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              Revogar credencial?
            </AlertDialogTitle>

            <AlertDialogDescription>
              O dispositivo perderá imediatamente o acesso às salas
              autorizadas. Se estiver conectado, sua sessão WebSocket
              será encerrada.

              {tokenToRevoke && (
                <span className="mt-2 block font-medium">
                  {tokenToRevoke.name}
                </span>
              )}
            </AlertDialogDescription>
          </AlertDialogHeader>

          <AlertDialogFooter>
            <AlertDialogCancel disabled={revokeMutation.isPending}>
              Cancelar
            </AlertDialogCancel>

            <AlertDialogAction
              render={<Button variant="destructive" />}
              disabled={revokeMutation.isPending}
              onClick={(event) => {
                event.preventDefault()
                handleRevoke()
              }}
            >
              {revokeMutation.isPending && (
                <LoaderCircle className="size-4 animate-spin" />
              )}
              Revogar credencial
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}