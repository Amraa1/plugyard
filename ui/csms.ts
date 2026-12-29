import { createHash } from "node:crypto"
import { createServer } from "node:http"
import type { AddressInfo } from "node:net"
import type { Duplex } from "node:stream"

export type Message = { id: string; action: string; body: any; answer?: any }
export type Csms = {
  // The address to give to chargers, and what they sent there.
  url: string
  messages: Message[]
  of: (id: string, action: string) => Message[]
  // Boot replies by charge point ID. Others are accepted.
  boots: Record<string, string>
  // call sends a request of the CSMS to a connected charger.
  call: (id: string, action: string, body: unknown) => void
  close: () => Promise<void>
}

export const badTag = "BADTAG"

// startCsms is a CSMS for tests that speaks OCPP 1.6J and 2.0.1. It accepts
// everything except badTag.
export async function startCsms(): Promise<Csms> {
  const messages: Message[] = []
  const boots: Csms["boots"] = {}
  const sockets = new Set<Duplex>()
  const chargers = new Map<string, (message: unknown) => void>()
  let transactions = 0

  function answer(id: string, action: string, body: any) {
    const now = new Date().toISOString()
    const verdict = (tag?: string) => ({ status: tag === badTag ? "Invalid" : "Accepted" })
    switch (action) {
      case "BootNotification": return { currentTime: now, interval: 300, status: boots[id] ?? "Accepted" }
      case "Heartbeat": return { currentTime: now }
      case "Authorize": return body.idToken ? { idTokenInfo: verdict(body.idToken.idToken) } : { idTagInfo: verdict(body.idTag) }
      case "StartTransaction": return { transactionId: ++transactions, idTagInfo: verdict(body.idTag) }
      case "TransactionEvent": return body.idToken ? { idTokenInfo: verdict(body.idToken.idToken) } : {}
      default: return {}
    }
  }

  const server = createServer((_, response) => response.end())
  // A charger can still be connecting when the CSMS closes, so every connection
  // counts, not only those that finished the handshake.
  server.on("connection", (socket) => {
    sockets.add(socket)
    socket.on("close", () => sockets.delete(socket))
  })
  server.on("upgrade", (request, socket) => {
    const id = decodeURIComponent(request.url!.split("/").pop()!)
    const protocol = String(request.headers["sec-websocket-protocol"]).split(",")[0].trim()
    const accept = createHash("sha1")
      .update(request.headers["sec-websocket-key"] + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11").digest("base64")
    socket.write("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n"
      + `Sec-WebSocket-Accept: ${accept}\r\nSec-WebSocket-Protocol: ${protocol}\r\n\r\n`)
    const send = (opcode: number, payload: Buffer) => {
      const size = payload.length < 126 ? Buffer.from([payload.length]) : Buffer.from([126, payload.length >> 8, payload.length & 255])
      if (socket.writable) socket.write(Buffer.concat([Buffer.from([0x80 | opcode]), size, payload]))
    }
    const text = (message: unknown) => send(1, Buffer.from(JSON.stringify(message)))
    chargers.set(id, text)
    messages.push({ id, action: "connect", body: {} })
    socket.on("error", () => {})

    let buffer = Buffer.alloc(0)
    socket.on("data", (data: Buffer) => {
      buffer = Buffer.concat([buffer, data])
      while (buffer.length >= 2) {
        let size = buffer[1] & 127
        let at = 2
        if (size === 126) {
          if (buffer.length < 4) return
          size = buffer.readUInt16BE(2)
          at = 4
        }
        if (buffer.length < at + 4 + size) return
        const mask = buffer.subarray(at, at + 4)
        const payload = Buffer.from(buffer.subarray(at + 4, at + 4 + size)).map((byte, i) => byte ^ mask[i % 4])
        const opcode = buffer[0] & 15
        buffer = buffer.subarray(at + 4 + size)
        if (opcode === 8) {
          send(8, Buffer.from(payload))
          socket.end()
        } else if (opcode === 9) send(10, Buffer.from(payload))
        else if (opcode === 1) {
          const [type, call, action, body] = JSON.parse(Buffer.from(payload).toString())
          if (type !== 2) continue
          const reply = answer(id, action, body)
          messages.push({ id, action, body, answer: reply })
          text([3, call, reply])
        }
      }
    })
  })
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve))
  let calls = 0
  return {
    url: `ws://127.0.0.1:${(server.address() as AddressInfo).port}/ocpp`,
    messages, boots,
    of: (id, action) => messages.filter((m) => m.id === id && m.action === action),
    call: (id, action, body) => chargers.get(id)!([2, "csms-" + ++calls, action, body]),
    close: () => new Promise((resolve) => {
      for (const socket of sockets) socket.destroy()
      server.close(() => resolve())
    }),
  }
}
