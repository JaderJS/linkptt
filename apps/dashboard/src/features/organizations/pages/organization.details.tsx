
import { useState, type FormEvent } from 'react'
import { Link } from '@tanstack/react-router'
import {
  AlertCircle,
  ArrowLeft,
  Building2,
  CalendarDays,
  LoaderCircle,
  Plus,
  Trash2,
  Users,
} from 'lucide-react'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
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

import type {
  AssignableOrganizationRole,
  OrganizationMemberResponse,
  OrganizationResponse,
} from '#/lib/api/linkptt.types'

import {
  useDashboardUserQuery,
  useOrganizationQuery,
} from '../hooks/use.organizations'

import {
  useAddOrganizationMemberMutation,
  useChangeOrganizationMemberRoleMutation,
  useRemoveOrganizationMemberMutation,
  useSetOrganizationMemberStatusMutation,
} from '../hooks/use.organizations.mutations'

const roleLabels: Record<OrganizationMemberResponse['role'], string> = {
  owner: 'Proprietário',
  admin: 'Administrador',
  operator: 'Operador',
  viewer: 'Visualizador',
}

const assignableRoleLabels: Record<AssignableOrganizationRole, string> = {
  admin: 'Administrador',
  operator: 'Operador',
  viewer: 'Visualizador',
}

function OrganizationStatus({
  status,
}: {
  status: OrganizationResponse['status']
}) {
  return (
    <Badge variant={status === 'active' ? 'secondary' : 'outline'}>
      <span
        className={
          status === 'active'
            ? 'mr-1.5 size-1.5 rounded-full bg-emerald-500'
            : 'mr-1.5 size-1.5 rounded-full bg-muted-foreground'
        }
      />
      {status === 'active' ? 'Ativa' : 'Suspensa'}
    </Badge>
  )
}

function MemberRole({
  role,
}: {
  role: OrganizationMemberResponse['role']
}) {
  return (
    <Badge variant={role === 'owner' ? 'default' : 'secondary'}>
      {roleLabels[role]}
    </Badge>
  )
}

function MemberStatus({
  status,
}: {
  status: OrganizationMemberResponse['status']
}) {
  return (
    <Badge variant={status === 'active' ? 'outline' : 'destructive'}>
      {status === 'active' ? 'Ativo' : 'Suspenso'}
    </Badge>
  )
}

function formatDate(value: string) {
  return new Intl.DateTimeFormat('pt-BR', {
    dateStyle: 'short',
    timeStyle: 'short',
  }).format(new Date(value))
}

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

export function OrganizationDetailsPage({
  organizationId,
}: {
  organizationId: string
}) {
  const organizationQuery = useOrganizationQuery(organizationId)
  const userQuery = useDashboardUserQuery()

  const addMemberMutation = useAddOrganizationMemberMutation()
  const changeRoleMutation = useChangeOrganizationMemberRoleMutation()
  const setMemberStatusMutation = useSetOrganizationMemberStatusMutation()
  const removeMemberMutation = useRemoveOrganizationMemberMutation()

  const [newMemberUserId, setNewMemberUserId] = useState('')
  const [newMemberRole, setNewMemberRole] =
    useState<AssignableOrganizationRole>('viewer')
  const [roleDrafts, setRoleDrafts] =
    useState<Record<string, AssignableOrganizationRole>>({})
  const [memberToRemove, setMemberToRemove] =
    useState<OrganizationMemberResponse | null>(null)
  const [formError, setFormError] = useState<string | null>(null)

  const organization = organizationQuery.data
  const currentUser = userQuery.data

  const currentMembership = organization?.members.find(
    (member) => member.user_id === currentUser?.sub,
  )

  const currentRole = currentMembership?.role

  const isOwner = currentRole === 'owner'
  const isAdmin = currentRole === 'admin'

  const canManageMembers =
    organization?.status === 'active' && (isOwner || isAdmin)

  const assignableRoles: AssignableOrganizationRole[] = isOwner
    ? ['admin', 'operator', 'viewer']
    : ['operator', 'viewer']

  const mutationError =
    addMemberMutation.error ??
    changeRoleMutation.error ??
    setMemberStatusMutation.error ??
    removeMemberMutation.error

  function canManageMember(member: OrganizationMemberResponse) {
    if (
      !canManageMembers ||
      member.role === 'owner' ||
      member.user_id === currentUser?.sub
    ) {
      return false
    }

    if (isOwner) {
      return true
    }

    return (
      isAdmin &&
      (member.role === 'operator' || member.role === 'viewer')
    )
  }

  function handleAddMember(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setFormError(null)

    const userId = newMemberUserId.trim()

    if (!userId) {
      setFormError('Informe o identificador do usuário.')
      return
    }

    if (
      organization?.members.some((member) => member.user_id === userId)
    ) {
      setFormError('Este usuário já pertence à organização.')
      return
    }

    addMemberMutation.mutate(
      {
        organizationId,
        userId,
        role: newMemberRole,
      },
      {
        onSuccess: () => {
          setNewMemberUserId('')
          setNewMemberRole('viewer')
        },
      },
    )
  }

  function handleChangeRole(member: OrganizationMemberResponse) {
    if (member.role === 'owner') {
      return
    }

    const role: AssignableOrganizationRole =
      roleDrafts[member.user_id] ?? member.role

    if (role === member.role) {
      return
    }

    changeRoleMutation.mutate(
      {
        organizationId,
        userId: member.user_id,
        role,
      },
      {
        onSuccess: () => {
          setRoleDrafts((previous) => {
            const next = { ...previous }
            delete next[member.user_id]
            return next
          })
        },
      },
    )
  }

  function handleToggleMemberStatus(member: OrganizationMemberResponse) {
    setMemberStatusMutation.mutate({
      organizationId,
      userId: member.user_id,
      status: member.status === 'active' ? 'suspended' : 'active',
    })
  }

  function handleRemoveMember() {
    if (!memberToRemove) {
      return
    }

    removeMemberMutation.mutate(
      {
        organizationId,
        userId: memberToRemove.user_id,
      },
      {
        onSuccess: () => {
          setMemberToRemove(null)
        },
      },
    )
  }

  if (organizationQuery.isPending || userQuery.isPending) {
    return (
      <div className="flex flex-col gap-6">
        <Skeleton className="h-8 w-56" />
        <Skeleton className="h-32 w-full" />
        <Skeleton className="h-64 w-full" />
      </div>
    )
  }

  if (organizationQuery.isError || !organization) {
    return (
      <div className="flex flex-col gap-4">
        <Button
          variant="outline"
          render={<Link to="/organizations" />}
        >
          <ArrowLeft className="size-4" />
          Voltar para organizações
        </Button>

        <ErrorMessage
          message={
            organizationQuery.error?.message ??
            'Não foi possível carregar a organização.'
          }
        />
      </div>
    )
  }

  return (
    <div className="flex flex-col gap-6">
      <section className="flex flex-col justify-between gap-4 sm:flex-row sm:items-start">
        <div className="flex flex-col gap-2">
          <Button
            variant="ghost"
            size="sm"
            className="w-fit px-0"
            render={<Link to="/organizations" />}
          >
            <ArrowLeft className="size-4" />
            Organizações
          </Button>

          <p className="text-sm text-muted-foreground">
            LINKPTT / ORGANIZAÇÕES / DETALHES
          </p>

          <h2 className="text-2xl font-semibold tracking-tight">
            {organization.name}
          </h2>

          <p className="break-all font-mono text-xs text-muted-foreground">
            {organization.id}
          </p>
        </div>

        <OrganizationStatus status={organization.status} />
      </section>

      {userQuery.isError && (
        <ErrorMessage message="Não foi possível identificar o usuário autenticado." />
      )}

      {mutationError && (
        <ErrorMessage
          message={
            mutationError instanceof Error
              ? mutationError.message
              : 'Não foi possível executar a operação.'
          }
        />
      )}

      {organization.status === 'suspended' && (
        <div className="rounded-md border border-amber-500/30 bg-amber-500/5 p-3 text-sm text-amber-700 dark:text-amber-400">
          Esta organização está suspensa. As operações de gerenciamento
          de membros estão desabilitadas.
        </div>
      )}

      <section className="grid gap-4 sm:grid-cols-3">
        <Card>
          <CardHeader className="flex flex-row items-center justify-between pb-2">
            <CardDescription>Membros</CardDescription>
            <Users className="size-4 text-muted-foreground" />
          </CardHeader>
          <CardContent>
            <div className="text-2xl font-semibold">
              {organization.members.length}
            </div>
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="flex flex-row items-center justify-between pb-2">
            <CardDescription>Seu papel</CardDescription>
            <Building2 className="size-4 text-muted-foreground" />
          </CardHeader>
          <CardContent>
            {currentMembership ? (
              <MemberRole role={currentMembership.role} />
            ) : (
              <span className="text-sm text-muted-foreground">
                Não identificado
              </span>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="flex flex-row items-center justify-between pb-2">
            <CardDescription>Criada em</CardDescription>
            <CalendarDays className="size-4 text-muted-foreground" />
          </CardHeader>
          <CardContent>
            <div className="text-sm font-medium">
              {formatDate(organization.created_at)}
            </div>
          </CardContent>
        </Card>
      </section>

      {canManageMembers && (
        <Card>
          <CardHeader>
            <CardTitle>Adicionar membro</CardTitle>
            <CardDescription>
              Informe o identificador da conta Fieldlink Identity.
              A pessoa precisa ter criado sua conta previamente.
            </CardDescription>
          </CardHeader>

          <CardContent>
            <form
              onSubmit={handleAddMember}
              className="flex flex-col gap-3"
            >
              <div className="flex flex-col gap-3 lg:flex-row">
                <Input
                  value={newMemberUserId}
                  onChange={(event) =>
                    setNewMemberUserId(event.target.value)
                  }
                  placeholder="Identificador do usuário (sub)"
                  maxLength={128}
                  required
                  disabled={addMemberMutation.isPending}
                  className="flex-1"
                />

                <select
                  value={newMemberRole}
                  onChange={(event) =>
                    setNewMemberRole(
                      event.target.value as AssignableOrganizationRole,
                    )
                  }
                  disabled={addMemberMutation.isPending}
                  className="h-8 rounded-lg border border-input bg-background px-3 text-sm"
                  aria-label="Papel do novo membro"
                >
                  {assignableRoles.map((role) => (
                    <option key={role} value={role}>
                      {assignableRoleLabels[role]}
                    </option>
                  ))}
                </select>

                <Button
                  type="submit"
                  disabled={
                    !newMemberUserId.trim() ||
                    addMemberMutation.isPending
                  }
                >
                  {addMemberMutation.isPending ? (
                    <LoaderCircle className="size-4 animate-spin" />
                  ) : (
                    <Plus className="size-4" />
                  )}
                  Adicionar membro
                </Button>
              </div>

              {formError && <ErrorMessage message={formError} />}

              <p className="text-xs text-muted-foreground">
                O usuário encontra seu identificador na página
                Minha conta do Fieldlink Identity. Não utilize o e-mail
                ou o nome de exibição.
              </p>
            </form>
          </CardContent>
        </Card>
      )}

      {addMemberMutation.isSuccess && (
        <div className="rounded-md border border-emerald-500/30 bg-emerald-500/5 p-3 text-sm text-emerald-700 dark:text-emerald-400">
          Membro adicionado com sucesso.
        </div>
      )}

      <Card>
        <CardHeader>
          <CardTitle>Membros da organização</CardTitle>
          <CardDescription>
            Usuários associados e seus respectivos papéis e status.
          </CardDescription>
        </CardHeader>

        <CardContent>
          {organization.members.length === 0 ? (
            <div className="flex min-h-32 items-center justify-center text-sm text-muted-foreground">
              Nenhum membro encontrado.
            </div>
          ) : (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Usuário</TableHead>
                  <TableHead>Papel</TableHead>
                  <TableHead>Status</TableHead>
                  <TableHead>Ingresso</TableHead>
                  {canManageMembers && (
                    <TableHead className="text-right">
                      Ações
                    </TableHead>
                  )}
                </TableRow>
              </TableHeader>

              <TableBody>
                {organization.members.map((member) => {
                  const canManage = canManageMember(member)
                  const selectedRole =
                    roleDrafts[member.user_id] ?? member.role

                  const roleChanged =
                    selectedRole !== member.role

                  return (
                    <TableRow key={member.user_id}>
                      <TableCell>
                        <div className="flex flex-col gap-1">
                          <span className="break-all font-mono text-xs">
                            {member.user_id}
                          </span>

                          {member.user_id === currentUser?.sub && (
                            <span className="text-xs text-muted-foreground">
                              Você
                            </span>
                          )}
                        </div>
                      </TableCell>

                      <TableCell>
                        <MemberRole role={member.role} />
                      </TableCell>

                      <TableCell>
                        <MemberStatus status={member.status} />
                      </TableCell>

                      <TableCell>
                        <span className="text-sm text-muted-foreground">
                          {formatDate(member.joined_at)}
                        </span>
                      </TableCell>

                      {canManageMembers && (
                        <TableCell>
                          {canManage ? (
                            <div className="flex min-w-64 flex-wrap justify-end gap-2">
                              <select
                                value={selectedRole}
                                onChange={(event) =>
                                  setRoleDrafts((previous) => ({
                                    ...previous,
                                    [member.user_id]:
                                      event.target.value as AssignableOrganizationRole,
                                  }))
                                }
                                disabled={changeRoleMutation.isPending}
                                aria-label={`Papel de ${member.user_id}`}
                                className="h-8 rounded-lg border border-input bg-background px-2 text-xs"
                              >
                                {assignableRoles.map((role) => (
                                  <option key={role} value={role}>
                                    {assignableRoleLabels[role]}
                                  </option>
                                ))}
                              </select>

                              <Button
                                size="sm"
                                variant="outline"
                                disabled={
                                  !roleChanged ||
                                  changeRoleMutation.isPending
                                }
                                onClick={() =>
                                  handleChangeRole(member)
                                }
                              >
                                Salvar papel
                              </Button>

                              <Button
                                size="sm"
                                variant="outline"
                                disabled={setMemberStatusMutation.isPending}
                                onClick={() =>
                                  handleToggleMemberStatus(member)
                                }
                              >
                                {setMemberStatusMutation.isPending ? (
                                  <LoaderCircle className="size-3 animate-spin" />
                                ) : null}
                                {member.status === 'active'
                                  ? 'Suspender'
                                  : 'Reativar'}
                              </Button>

                              <Button
                                size="sm"
                                variant="destructive"
                                disabled={removeMemberMutation.isPending}
                                onClick={() =>
                                  setMemberToRemove(member)
                                }
                              >
                                <Trash2 className="size-3" />
                                Remover
                              </Button>
                            </div>
                          ) : (
                            <span className="text-xs text-muted-foreground">
                              —
                            </span>
                          )}
                        </TableCell>
                      )}
                    </TableRow>
                  )
                })}
              </TableBody>
            </Table>
          )}
        </CardContent>
      </Card>

      <AlertDialog
        open={memberToRemove !== null}
        onOpenChange={(open) => {
          if (!open && !removeMemberMutation.isPending) {
            setMemberToRemove(null)
          }
        }}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              Remover membro da organização?
            </AlertDialogTitle>

            <AlertDialogDescription>
              A pessoa perderá o vínculo com esta organização.
              Sua conta Fieldlink Identity continuará existindo e
              poderá participar de outras organizações.

              {memberToRemove && (
                <span className="mt-2 block break-all font-mono text-xs">
                  {memberToRemove.user_id}
                </span>
              )}
            </AlertDialogDescription>
          </AlertDialogHeader>

          <AlertDialogFooter>
            <AlertDialogCancel disabled={removeMemberMutation.isPending}>
              Cancelar
            </AlertDialogCancel>

            <AlertDialogAction
              render={<Button variant="destructive" />}
              disabled={removeMemberMutation.isPending}
              onClick={(event) => {
                event.preventDefault()
                handleRemoveMember()
              }}
            >
              {removeMemberMutation.isPending && (
                <LoaderCircle className="size-4 animate-spin" />
              )}
              Remover membro
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}
