import { readFileSync } from 'node:fs'
import { describe, expect, test } from 'bun:test'
import {
  CURRENT_PROTOCOL_VERSION,
  CONTROL_MESSAGE_TYPES,
  ProtocolError,
  decodeControlMessage,
  encodeControlMessage,
  parseControlPayload,
} from '../src/index.js'

interface CompatibilityFixture {
  control: {
    encoded: string
  }
}

const fixture = JSON.parse(
  readFileSync(
    new URL('../../../pkg/protocol/testdata/compatibility.json', import.meta.url),
    'utf8',
  ),
) as CompatibilityFixture

describe('control message codec', () => {
  test('matches the shared Go/TypeScript JSON fixture', () => {
    const decoded = decodeControlMessage(fixture.control.encoded)

    expect(decoded).toEqual({
      version: CURRENT_PROTOCOL_VERSION,
      type: CONTROL_MESSAGE_TYPES[6],
      request_id: 'request-001',
      payload: { room_id: 'room-001' },
    })
    expect(encodeControlMessage(decoded)).toBe(fixture.control.encoded)
  })

  test('accepts unknown non-empty message types for forward compatibility', () => {
    const decoded = decodeControlMessage(
      '{"version":1,"type":"vendor.extension","payload":{}}',
    )
    expect(decoded.type).toBe('vendor.extension')
  })

  test('rejects unsupported versions', () => {
    expect(() =>
      decodeControlMessage('{"version":99,"type":"ptt.request"}'),
    ).toThrow(ProtocolError)
  })

  test('rejects an empty message type', () => {
    expect(() =>
      decodeControlMessage('{"version":1,"type":"  "}'),
    ).toThrow(ProtocolError)
  })

  test('validates payloads using the known message contract', () => {
    const payload = parseControlPayload('ptt.granted', {
      room_id: 'room-001',
      participant_id: 'participant-001',
      lease_id: 'lease-001',
      expires_at: '2026-12-10T12:00:00Z',
    })

    expect(payload.lease_id).toBe('lease-001')
    expect(() => parseControlPayload('ptt.granted', { room_id: 'room-001' })).toThrow(
      ProtocolError,
    )
  })

  test('rejects oversized messages by UTF-8 byte length', () => {
    const oversized = {
      version: 1,
      type: 'extension',
      payload: 'a'.repeat(65 * 1024),
    } as const
    expect(() => encodeControlMessage(oversized)).toThrow(ProtocolError)
  })
})
