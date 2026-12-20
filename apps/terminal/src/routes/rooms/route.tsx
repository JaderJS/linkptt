import { createFileRoute, Outlet } from "@tanstack/react-router";

import { LinkPTTProvider } from "#/lib/linkptt/linkptt.provider";
import {
  getTerminalRooms,
  getTerminalRoomMemberships,
} from "#/lib/linkptt/rooms.functions";

export const Route = createFileRoute("/rooms")({
  loader: async () => {
    const [availableRooms, memberships] = await Promise.all([
      getTerminalRooms(),
      getTerminalRoomMemberships(),
    ]);

    return {
      availableRooms,
      memberships,
      initialRoomIds: memberships.map((membership) => membership.room_id),
    };
  },
  component: RoomsLayout,
});

function RoomsLayout() {
  const { initialRoomIds } = Route.useLoaderData();

  return (
    <LinkPTTProvider enabled initialRoomIds={initialRoomIds}>
      <Outlet />
    </LinkPTTProvider>
  );
}
