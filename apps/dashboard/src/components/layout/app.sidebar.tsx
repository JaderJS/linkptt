import { Link, useRouterState } from "@tanstack/react-router";
import { Sidebar, SidebarContent, SidebarFooter, SidebarGroup, SidebarGroupContent, SidebarGroupLabel, SidebarHeader, SidebarMenu, SidebarMenuButton, SidebarMenuItem, SidebarRail } from "#/components/ui/sidebar";
import { Activity } from "react";
import {
  AudioLines,
  LayoutDashboard,
  Radio,
  RadioTower,
  Users,
  KeyRound,
  Building2
} from 'lucide-react'

const navigation = [
  {
    title: 'Visão geral',
    url: '/',
    icon: LayoutDashboard,
  },
  {
    title: 'Salas',
    url: '/rooms',
    icon: Radio,
  },
  {
    title: 'Participantes',
    url: '/participants',
    icon: Users,
  },
  {
    title: 'Monitoramento',
    url: '/monitoring',
    icon: Activity,
  },
  {
    title: 'Dispositivos',
    url: '/devices',
    icon: KeyRound,
  },
  {
    title: 'Gravações',
    url: '/recordings',
    icon: AudioLines,
  },
  {
    title: 'Organizações',
    url: '/organizations',
    icon: Building2,
  },
] as const


export function AppSidebar() {
  const pathname = useRouterState({ select: (state) => state.location.pathname })

  return (
    <Sidebar collapsible="icon">
      <SidebarHeader>
        <SidebarMenu>
          <SidebarMenuItem>
            <SidebarMenuButton
              render={<Link to="/" />}
              size="lg"
              tooltip="LinkPTT"
            >
              <div className="flex aspect-square size-9 items-center justify-center rounded-lg bg-sidebar-primary text-sidebar-primary-foreground">
                <RadioTower className="size-5" />
              </div>

              <div className="grid flex-1 text-left text-sm leading-tight">
                <span className="truncate font-semibold">
                  LinkPTT
                </span>
                <span className="truncate text-xs text-muted-foreground">
                  Management Console
                </span>
              </div>
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>
      </SidebarHeader>

      <SidebarContent>
        <SidebarGroup>
          <SidebarGroupLabel>
            Plataforma
          </SidebarGroupLabel>

          <SidebarGroupContent>
            <SidebarMenu>
              {navigation.map((item) => {
                const Icon = item.icon
                const isActive =
                  pathname === item.url ||
                  (item.url !== '/' &&
                    pathname.startsWith(`${item.url}/`))

                return (
                  <SidebarMenuItem key={item.url}>
                    <SidebarMenuButton
                      render={<Link to={item.url} />}
                      isActive={isActive}
                      tooltip={item.title}
                    >
                      {/** biome-ignore lint/correctness/noChildrenProp: <explanation> */}
                      <Icon children={undefined} />
                      <span>{item.title}</span>
                    </SidebarMenuButton>
                  </SidebarMenuItem>
                )
              })}
            </SidebarMenu>
          </SidebarGroupContent>
        </SidebarGroup>
      </SidebarContent>

      <SidebarFooter>
        <div className="flex items-center gap-2 rounded-lg border border-sidebar-border p-3 group-data-[collapsible=icon]:hidden">
          <span className="size-2 rounded-full bg-muted-foreground" />

          <div className="grid flex-1 text-xs leading-tight">
            <span className="font-medium">
              Servidor
            </span>
            <span className="text-muted-foreground">
              API não integrada
            </span>
          </div>
        </div>
      </SidebarFooter>

      <SidebarRail />
    </Sidebar>
  )
}