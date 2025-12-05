
# Simple Chatroom (Go + RPC + Real-Time Broadcasting)

![go](https://img.shields.io/badge/go-1.25-blue) ![status](https://img.shields.io/badge/status-development-yellow) ![docker-pulls](https://img.shields.io/docker/pulls/moazloaie/simple_chatroom?logo=docker)

A real-time chatroom written in Go using the native `net/rpc` package for efficient client-server communication and Go concurrency primitives (goroutines, channels, and mutexes) for message broadcasting. The implementation keeps the latest 1000 messages in memory and broadcasts all messages to connected clients in real-time.

## Architecture

### Before: Pull-Based Model

Clients had to explicitly request history via RPC calls to see messages. No real-time awareness of other users or their messages.

### Now: Push-Based Real-Time Broadcasting

- **Client Registry:** Server tracks all connected clients using a thread-safe map protected by `sync.Mutex`.
- **Broadcast Channel:** Internal buffered channel (`chan *BroadcastMessage`) distributes messages to all clients.
- **Per-Client Channels:** Each connected client has a dedicated goroutine-safe channel for receiving pushed messages.
- **Background Broadcast Loop:** A dedicated goroutine processes all broadcast events and delivers them to client channels.
- **Join/Leave Notifications:** When a client joins or leaves, all other clients are notified with `"User [username] joined"` and `"User [username] left"` messages.
- **Message Broadcasting:** When any client sends a message, it is immediately broadcast to all other connected clients (no self-echo).

## Why net/rpc?

Go's native RPC package provides type-safe, efficient communication between Go programs. It offers excellent performance, built-in concurrent handling of connections, and seamless integration with Go's type system.

## Concurrency Model

- **Goroutines:** Server spawns a new goroutine per RPC connection (via `rpc.ServeConn`). Clients listen for broadcasts in background goroutines.
- **Channels:**
  - `broadcastChan` (buffered, cap 100): Central channel for all broadcast events
  - Per-client channels (buffered, cap 50): Each client has a dedicated channel for receiving messages
- **Mutexes:**
  - `mu sync.RWMutex`: Protects message storage and counters
  - `clientsMu sync.Mutex`: Protects the client registry map for concurrent access
  
All shared state is properly synchronized to prevent race conditions and ensure thread-safety.

## Key Components

- 📦 `pkg/chat` — core types and the `ChatService` implementation (`pkg/chat/api.go`). Features real-time broadcasting with goroutines and channels; thread-safe client registry with mutex; automatic message distribution loop.
- 🖥️ `cmd/server` — RPC server implementation using Go's net/rpc package for efficient communication (`cmd/server/main.go`). Initializes broadcast infrastructure on startup.
- 🧑‍💻 `cmd/client` — interactive terminal client that connects via RPC, joins the chat, and listens for real-time broadcast messages in a background goroutine (`cmd/client/main.go`).

## Quick Start (PowerShell)

### Server

1. Build the server

    ```powershell
    go build ./cmd/server
    ```

2. Run the server (default port 8080)

    ```powershell
    .\server.exe -port 8080
    ```

The server supports graceful shutdown via Ctrl+C.

Server flags:

- **`-port <n>`** — port to listen on (default `8080`)
- **`-logfile <path>`** — write logs to file instead of stdout

### Client

1. Build the client

    ```powershell
    go build ./cmd/client
    ```

2. Run the client and follow the prompt

    ```powershell
    .\client.exe -server localhost:8080
    ```

When you start a client, you will:

1. Enter a username
2. Receive confirmation that you joined (and all other clients are notified)
3. See real-time messages from other clients as they type
4. Be able to send messages that are instantly broadcast to others

## Usage

### Client Commands

- **`/help`** — show help and available commands
- **`/history [sinceID]`** — fetch your own messages. If `sinceID` omitted or `0`, returns all messages for your user.
- **`/whoami`** — print current username
- **`/exit`** — quit the client (sends leave notification)
- Any other text — sent as a message; instantly broadcast to all other connected clients

### Real-Time Events

When a client starts, all other clients see:

```bash
[System] User [username] joined
```

When a message is sent, all other clients see:

```bash
[[sender's username] [message text]
```

When a client exits, all other clients see:

```bash
[System] User [username] left
```

### Server RPC Interface

The server exposes the following RPC methods:

#### ChatService.JoinChat

- **Args:** `JoinChatArgs{ Username string }`
- **Reply:** `JoinChatReply{ OK bool, Error string, ClientID string }`
- **Effect:** Registers the client, assigns a unique `ClientID`, and broadcasts a join notification to all other clients.

#### ChatService.LeaveChat

- **Args:** `LeaveChatArgs{ ClientID string, Username string }`
- **Reply:** `LeaveChatReply{ OK bool, Error string }`
- **Effect:** Unregisters the client and broadcasts a leave notification to all other clients.

#### ChatService.SendMessage

- **Args:** `SendMessageArgs{ Author string, Text string }`
- **Reply:** `SendMessageReply{ OK bool, Error string }`
- **Effect:** Appends the message to history and broadcasts it to all other connected clients (not sent back to the sender).

#### ChatService.ReceiveBroadcast

- **Args:** `ReceiveBroadcastArgs{ ClientID string }`
- **Reply:** `ReceiveBroadcastReply{ Message *BroadcastMessage }`
- **Effect:** Blocks until a broadcast message is available for this client, then returns it. Used by clients in a listening goroutine.

#### ChatService.GetHistory (legacy)

- **Args:** `GetHistoryArgs{ Author string, SinceID int64 }`
- **Reply:** `GetHistoryReply{ Messages []Message }`
- **Effect:** Returns messages authored by the specified user (for backwards compatibility and manual history retrieval).

Where `BroadcastMessage` is:

```go
type BroadcastMessage struct {
    Type      string    // "join", "leave", or "message"
    ClientID  string    // sender's client ID
    Username  string    // sender's username
    Text      string    // message content or notification text
    Timestamp time.Time // server timestamp
}
```

## Notes & Limitations

- **In-memory storage:** Restarting the server clears the history and disconnects all clients.
- **No authentication:** The server trusts the `Username` value provided by clients. For real deployments add authentication and server-side identity verification.
- **CLI input cap:** The CLI enforces an ~8KB input cap per message; the server itself does not limit message size today.
- **Channel buffer limits:** If a client is slow to receive messages, old broadcasts are dropped (logged as `BROADCAST_DROP`). Increase channel buffer sizes if needed.

## Project Files

- **`pkg/chat/api.go`** — core types and `ChatService` with real-time broadcasting
- **`cmd/server/main.go`** — RPC server implementation
- **`cmd/client/main.go`** — interactive client with broadcast listener

## Docker ([Docker Hub Link](https://hub.docker.com/repository/docker/moazloaie/simple_chatroom/general))

This project includes Dockerfiles and a `docker-compose.yml` to build and run the server and client containers locally.

### Images

- **Server image:** `moazloaie/simple_chatroom:server`
- **Client image:** `moazloaie/simple_chatroom:client`

### Build (PowerShell)

Run these from the repository root so the Dockerfiles can access top-level files like `go.mod`:

```powershell
docker build -t moazloaie/simple_chatroom:server -f cmd/server/Dockerfile .
docker build -t moazloaie/simple_chatroom:client -f cmd/client/Dockerfile .
```

### Run with Docker (single containers)

Start the server and publish port 8080 to the host:

```powershell
docker run --rm -d -p 8080:8080 --name simple_chatroom-server moazloaie/simple_chatroom:server
```

Run the client interactively and point it to the host server (Docker Desktop on Windows exposes `host.docker.internal`):

```powershell
docker run --rm -it --name simple_chatroom-client moazloaie/simple_chatroom:client -server host.docker.internal:8080
```

### Run with Docker Compose (recommended for local dev)

The compose file defines a `server` service (background) and a `client` service in the `client` profile (interactive). Recommended workflow:

1. Start the server only (detached):

    ```powershell
    docker compose up -d server
    ```

2. Run the client interactively (attached to the compose network):

    ```powershell
    docker compose run --rm client -server server:8080
    ```

Notes:

- Running `docker compose up` without arguments will start services in your compose file. The `client` service is in a profile and will not start unless explicitly included or run with `docker compose run`.
- If you want both services started automatically (not recommended for most dev workflows because the client is interactive), remove the `client` profile and run `docker compose up`.
- To persist server logs or data, mount a host directory into the server container and pass `-logfile`:

```powershell
docker run --rm -d -p 8080:8080 -v ${PWD}\data:/data --name simple_chatroom-server moazloaie/simple_chatroom:server -logfile /data/server.log
```

## Future Improvements

- ✅ **Real-time broadcasting** with goroutines, channels, and mutexes
- ✅ **Join/leave notifications** for all connected clients
- 🔐 **Add authentication** so clients can't impersonate each other
- 💾 **Add persistence** so history survives restarts
- 🧪 **Add unit tests** for `pkg/chat`

## License

This project is licensed under the MIT License.

```text
MIT License

Copyright (c) 2025

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```
