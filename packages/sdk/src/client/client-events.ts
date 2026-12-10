import type { ControlMessage } from '../contracts/control-message.js';
import type { TransportCloseInfo } from '../ports/control-transport.js';

export type ConnectionState =
  | 'idle'
  | 'connecting'
  | 'connected'
  | 'disconnecting'
  | 'disconnected';

export interface ConnectionStateChange {
  readonly previous: ConnectionState;
  readonly current: ConnectionState;
}

export interface LinkPTTClientEvents {
  'connection.state': ConnectionStateChange;
  'connection.closed': TransportCloseInfo;
  'control.message': ControlMessage;
}
