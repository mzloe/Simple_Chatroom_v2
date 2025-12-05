package chat

import (
	"errors"
	"fmt"
	"log"
	"net"
	"net/rpc"
	"sync"
	"time"
)

// Message represents a single chat message.
type Message struct {
	ID        int64     // unique message id
	Author    string    // username or client id
	Text      string    // message body
	Timestamp time.Time // when the server recorded the message
}

// SendMessageArgs are provided by clients when sending a message.
type SendMessageArgs struct {
	Author string
	Text   string
}

// SendMessageReply is returned after sending a message.
type SendMessageReply struct {
	OK    bool
	Error string
}

// GetHistoryArgs requests messages for a specific Author.
type GetHistoryArgs struct {
	Author  string
	SinceID int64 // optional, 0 means all
}

// GetHistoryReply contains the messages returned to the client.
type GetHistoryReply struct {
	Messages []Message
}

// JoinChatArgs contains the username of the joining client.
type JoinChatArgs struct {
	Username string
}

// JoinChatReply contains the result of joining and the client ID.
type JoinChatReply struct {
	OK       bool
	Error    string
	ClientID string
}

// LeaveChatArgs contains the client ID of the leaving client.
type LeaveChatArgs struct {
	ClientID string
	Username string
}

// LeaveChatReply contains the result of leaving.
type LeaveChatReply struct {
	OK    bool
	Error string
}

// BroadcastMessage represents a message to be broadcasted to clients.
type BroadcastMessage struct {
	Type      string    // "join", "leave", or "message"
	ClientID  string    // who sent it
	Username  string    // username of the client
	Text      string    // message content
	Timestamp time.Time // when the server recorded it
}

// ReceiveBroadcastArgs is used by clients to subscribe to broadcasts.
type ReceiveBroadcastArgs struct {
	ClientID string // client's unique ID
}

// ReceiveBroadcastReply returns broadcast messages to waiting clients.
type ReceiveBroadcastReply struct {
	Message *BroadcastMessage
}

// Client represents a connected client with a broadcast channel.
type Client struct {
	ID       string
	Username string
	Channel  chan *BroadcastMessage
}

// ChatService implements the RPC methods for the chatroom.
// It is safe for concurrent use with goroutines, channels, and a Mutex for the client registry.
type ChatService struct {
	mu            sync.RWMutex           // protects storage, nextID, and clients map
	nextID        int64                  // for message IDs
	nextClientID  int64                  // for client IDs
	storage       []Message              // message storage (last 1000)
	listener      net.Listener           // for graceful shutdown
	clients       map[string]*Client     // registry of connected clients, keyed by ClientID
	clientsMu     sync.Mutex             // protects the clients map for concurrent access
	broadcastChan chan *BroadcastMessage // internal channel for broadcasts
}

// NewChatService creates and returns a ready-to-use ChatService.
func NewChatService() *ChatService {
	svc := &ChatService{
		nextID:        1,
		nextClientID:  1,
		storage:       make([]Message, 0, 64),
		clients:       make(map[string]*Client),
		broadcastChan: make(chan *BroadcastMessage, 100), // buffered channel for broadcasts
	}
	// Start the broadcast loop in a background goroutine
	go svc.broadcastLoop()
	return svc
}

// RegisterService registers the ChatService with an RPC server.
func (s *ChatService) RegisterService() error {
	return rpc.RegisterName("ChatService", s)
}

// ServeRPC starts listening for RPC connections on the given network and address.
// It can be stopped by calling Shutdown. The function will return with nil error
// when shutdown is called, or with an error if there's a failure in accepting
// new connections.
func (s *ChatService) ServeRPC(network, addr string) error {
	var err error
	s.mu.Lock()
	defer s.mu.Unlock()
	s.listener, err = net.Listen(network, addr)
	if err != nil {
		return err
	}
	// Release the lock after we've created the listener
	s.mu.Unlock()

	for {
		conn, err := s.listener.Accept()
		if err != nil {
			// Check if error is due to closed listener
			if err, ok := err.(*net.OpError); ok && err.Op == "accept" {
				return nil // Return without error as this is a normal shutdown
			}
			log.Printf("accept error: %v", err)
			return err
		}
		go rpc.ServeConn(conn)
	}
}

// SendMessage appends a message authored by args.Author to the server history and broadcasts it.
func (s *ChatService) SendMessage(args SendMessageArgs, reply *SendMessageReply) error {
	if reply == nil {
		return errors.New("internal: nil reply")
	}
	if args.Author == "" {
		reply.OK = false
		reply.Error = "author required"
		log.Printf("ERROR method=SendMessage reason=missing-author")
		return errors.New(reply.Error)
	}
	if args.Text == "" {
		// Allow empty text but log
		log.Printf("SEND client=%s text=<empty>", args.Author)
	}

	s.mu.Lock()
	id := s.nextID
	s.nextID++
	msg := Message{
		ID:        id,
		Author:    args.Author,
		Text:      args.Text,
		Timestamp: time.Now().UTC(),
	}

	// Keep only the last 1000 messages to prevent unbounded growth
	if len(s.storage) >= 1000 {
		s.storage = append(s.storage[1:], msg)
	} else {
		s.storage = append(s.storage, msg)
	}
	s.mu.Unlock()

	log.Printf("SEND client=%s id=%d text=%s", args.Author, msg.ID, args.Text)

	// Broadcast the message to all other connected clients
	broadcastMsg := &BroadcastMessage{
		Type:      "message",
		ClientID:  args.Author, // Using Author as ClientID for now (will be updated with proper client ID)
		Username:  args.Author,
		Text:      args.Text,
		Timestamp: msg.Timestamp,
	}
	s.broadcastChan <- broadcastMsg

	reply.OK = true
	reply.Error = ""
	return nil
}

// Shutdown gracefully shuts down the RPC server by closing the listener.
func (s *ChatService) Shutdown() {
	s.mu.Lock()
	if s.listener != nil {
		s.listener.Close()
		s.listener = nil
	}
	s.mu.Unlock()

	// Close all client channels
	s.clientsMu.Lock()
	for _, c := range s.clients {
		close(c.Channel)
	}
	s.clients = make(map[string]*Client)
	s.clientsMu.Unlock()
}

// GetHistory returns messages authored by args.Author. If SinceID>0 only messages
// with ID > SinceID are returned.
func (s *ChatService) GetHistory(args GetHistoryArgs, reply *GetHistoryReply) error {
	if reply == nil {
		return errors.New("internal: nil reply")
	}
	if args.Author == "" {
		log.Printf("ERROR method=GetHistory reason=missing-author")
		return errors.New("author required")
	}

	s.mu.RLock()
	// Make a copy of matching messages to avoid holding lock while returning.
	var out []Message
	for _, m := range s.storage {
		if m.Author != args.Author {
			continue
		}
		if args.SinceID > 0 && m.ID <= args.SinceID {
			continue
		}
		out = append(out, m)
	}
	s.mu.RUnlock()

	// Return results
	reply.Messages = out
	log.Printf("HISTORY client=%s returned=%d since=%d", args.Author, len(out), args.SinceID)
	return nil
}

// JoinChat registers a client and notifies all other clients.
func (s *ChatService) JoinChat(args JoinChatArgs, reply *JoinChatReply) error {
	if reply == nil {
		return errors.New("internal: nil reply")
	}
	if args.Username == "" {
		reply.OK = false
		reply.Error = "username required"
		return errors.New(reply.Error)
	}

	s.mu.Lock()
	clientID := "client_" + fmt.Sprintf("%d", s.nextClientID)
	s.nextClientID++
	s.mu.Unlock()

	client := &Client{
		ID:       clientID,
		Username: args.Username,
		Channel:  make(chan *BroadcastMessage, 50), // buffered channel per client
	}

	s.clientsMu.Lock()
	s.clients[clientID] = client
	s.clientsMu.Unlock()

	log.Printf("JOIN client=%s username=%s", clientID, args.Username)

	// Notify all other clients that this user joined
	joinMsg := &BroadcastMessage{
		Type:      "join",
		ClientID:  clientID,
		Username:  args.Username,
		Text:      "User " + args.Username + " joined",
		Timestamp: time.Now().UTC(),
	}
	s.broadcastChan <- joinMsg

	reply.OK = true
	reply.ClientID = clientID
	reply.Error = ""
	return nil
}

// LeaveChat unregisters a client and notifies all other clients.
func (s *ChatService) LeaveChat(args LeaveChatArgs, reply *LeaveChatReply) error {
	if reply == nil {
		return errors.New("internal: nil reply")
	}
	if args.ClientID == "" {
		reply.OK = false
		reply.Error = "clientID required"
		return errors.New(reply.Error)
	}

	s.clientsMu.Lock()
	client, exists := s.clients[args.ClientID]
	if exists {
		delete(s.clients, args.ClientID)
		close(client.Channel)
	}
	s.clientsMu.Unlock()

	if exists {
		log.Printf("LEAVE client=%s username=%s", args.ClientID, args.Username)

		// Notify all other clients that this user left
		leaveMsg := &BroadcastMessage{
			Type:      "leave",
			ClientID:  args.ClientID,
			Username:  args.Username,
			Text:      "User " + args.Username + " left",
			Timestamp: time.Now().UTC(),
		}
		s.broadcastChan <- leaveMsg
	}

	reply.OK = true
	reply.Error = ""
	return nil
}

// ReceiveBroadcast allows clients to receive broadcast messages via long-polling.
// This method blocks until a message is available.
func (s *ChatService) ReceiveBroadcast(args ReceiveBroadcastArgs, reply *ReceiveBroadcastReply) error {
	if reply == nil {
		return errors.New("internal: nil reply")
	}
	if args.ClientID == "" {
		return errors.New("clientID required")
	}

	s.clientsMu.Lock()
	client, exists := s.clients[args.ClientID]
	s.clientsMu.Unlock()

	if !exists {
		return errors.New("client not found")
	}

	// Block and wait for a broadcast message on the client's channel
	// This will receive from the broadcast loop
	msg, ok := <-client.Channel
	if !ok {
		// Channel closed (client is leaving)
		return errors.New("client disconnected")
	}

	reply.Message = msg
	return nil
}

// broadcastLoop runs in a background goroutine and distributes messages to all connected clients.
func (s *ChatService) broadcastLoop() {
	for msg := range s.broadcastChan {
		// Skip sending to the client that triggered this (for join/leave events, we skip the sender)
		s.clientsMu.Lock()
		for clientID, client := range s.clients {
			// For join/leave messages, don't send back to the originating client
			if msg.Type != "message" && clientID == msg.ClientID {
				continue
			}
			// For regular messages, don't send back to the sender
			if msg.Type == "message" && clientID == msg.ClientID {
				continue
			}

			// Send message to client's channel (non-blocking send to avoid deadlocks)
			select {
			case client.Channel <- msg:
				// Sent successfully
			default:
				// Channel full, log and skip (client too slow)
				log.Printf("BROADCAST_DROP client=%s reason=channel-full", clientID)
			}
		}
		s.clientsMu.Unlock()
	}
}
