import type {
  FloorControlSnapshot,
  FloorDenial,
  FloorErrorEvent,
  FloorLease,
  FloorRemoteLeaseEvent,
  FloorReleasedEvent,
} from './floor-types.js';

export interface FloorControlEvents {
  state: FloorControlSnapshot;
  'floor.granted': FloorLease;
  'floor.denied': FloorDenial;
  'floor.renewed': FloorLease;
  'floor.released': FloorReleasedEvent;
  'floor.expired': FloorLease;
  'floor.lost': { readonly roomId: string; readonly lease?: FloorLease };
  'floor.remote.granted': FloorRemoteLeaseEvent;
  'floor.remote.renewed': FloorRemoteLeaseEvent;
  'floor.remote.released': FloorRemoteLeaseEvent;
  'floor.remote.expired': FloorRemoteLeaseEvent;
  'floor.error': FloorErrorEvent;
}
