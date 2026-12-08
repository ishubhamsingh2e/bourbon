package chat

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/auth"
	"github.com/ishubhamsingh2e/bourbon/adapters/stdlib/auth/providers/jwt"
	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/realtime"
	"github.com/ishubhamsingh2e/bourbon/framework/router"
)

// Handler serves room management, message posting, and SSE realtime streams.
type Handler struct {
	store  *Store
	hub    realtime.Hub
	tokens *jwt.Provider
}

// NewHandler constructs a chat API + SSE Handler backed by pure-stdlib JWT.
func NewHandler(store *Store, hub realtime.Hub, secret []byte) *Handler {
	return &Handler{
		store:  store,
		hub:    hub,
		tokens: jwt.NewHMAC(secret),
	}
}

type roomRequest struct {
	Password    string `json:"password"`
	DisplayName string `json:"display_name"`
}

type messageRequest struct {
	Body string `json:"body"`
}

// CreateRoom generates a random room protected by the supplied password and issues an access token.
func (h *Handler) CreateRoom(c *core.Context) error {
	var req roomRequest
	if err := c.BindJSON(&req); err != nil {
		return core.BadRequest("Invalid JSON payload")
	}
	password := strings.TrimSpace(req.Password)
	if len(password) < 3 {
		return core.BadRequest("Password must be at least 3 characters")
	}
	displayName := strings.TrimSpace(req.DisplayName)
	if displayName == "" {
		displayName = "Anonymous"
	}

	code, err := h.store.CreateRoom(password)
	if err != nil {
		return err
	}

	token, err := h.issueRoomToken(c, code, displayName)
	if err != nil {
		return err
	}

	return c.JSON(http.StatusCreated, map[string]any{
		"code":         code,
		"token":        token,
		"display_name": displayName,
		"messages":     []Message{},
	})
}

// JoinRoom verifies the room code and password and issues an access token.
func (h *Handler) JoinRoom(c *core.Context) error {
	code := strings.ToUpper(strings.TrimSpace(c.Param("code")))
	var req roomRequest
	if err := c.BindJSON(&req); err != nil {
		return core.BadRequest("Invalid JSON payload")
	}
	displayName := strings.TrimSpace(req.DisplayName)
	if displayName == "" {
		displayName = "Anonymous"
	}

	msgs, err := h.store.Join(code, strings.TrimSpace(req.Password))
	if err != nil {
		if errors.Is(err, ErrRoomNotFound) {
			return core.NotFound("Room not found")
		}
		if errors.Is(err, ErrInvalidPassword) {
			return &core.Error{Status: http.StatusUnauthorized, Message: "Incorrect room password"}
		}
		return err
	}

	token, err := h.issueRoomToken(c, code, displayName)
	if err != nil {
		return err
	}

	return c.JSON(http.StatusOK, map[string]any{
		"code":         code,
		"token":        token,
		"display_name": displayName,
		"messages":     msgs,
	})
}

// ListMessages returns current room messages for authenticated room members.
func (h *Handler) ListMessages(c *core.Context) error {
	code, _, err := h.authorizeRoom(c)
	if err != nil {
		return err
	}
	msgs, err := h.store.Messages(code)
	if err != nil {
		return core.NotFound("Room not found")
	}
	return c.JSON(http.StatusOK, map[string]any{"messages": msgs})
}

// PostMessage validates, stores, and broadcasts a realtime chat message to all room listeners.
func (h *Handler) PostMessage(c *core.Context) error {
	code, displayName, err := h.authorizeRoom(c)
	if err != nil {
		return err
	}

	var req messageRequest
	if err := c.BindJSON(&req); err != nil {
		return core.BadRequest("Invalid JSON payload")
	}
	body := strings.TrimSpace(req.Body)
	if body == "" || len(body) > 1000 {
		return core.BadRequest("Message body must be 1 to 1000 characters")
	}

	msg, err := h.store.AppendMessage(code, displayName, body)
	if err != nil {
		return core.NotFound("Room not found")
	}

	_ = h.hub.Broadcast(c.Context(), "room:"+code, realtime.Message{
		Event:   "message",
		Channel: "room:" + code,
		Data:    msg,
	})

	return c.JSON(http.StatusCreated, msg)
}

// Stream opens a realtime Server-Sent Events connection for the room using Bourbon's realtime.SSEHandler.
func (h *Handler) Stream(c *core.Context) error {
	code, _, err := h.authorizeRoom(c)
	if err != nil {
		return err
	}

	return core.WrapHTTP(realtime.SSEHandler(h.hub, "room:"+code, 15*time.Second))(c)
}

// StreamHTTP serves SSE streams on the dedicated HTTP/2 realtime server.
func (h *Handler) StreamHTTP() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		if len(parts) < 4 {
			http.Error(w, "invalid room path", http.StatusBadRequest)
			return
		}
		code := strings.ToUpper(strings.TrimSpace(parts[2]))
		token := strings.TrimSpace(r.URL.Query().Get("token"))
		p, err := h.tokens.Verify(r.Context(), auth.Credential{Scheme: "bearer", Raw: token})
		if err != nil {
			http.Error(w, "invalid or missing room token", http.StatusUnauthorized)
			return
		}
		roomClaim, _ := p.Metadata["room"].(string)
		if roomClaim != code {
			http.Error(w, "invalid or missing room token", http.StatusUnauthorized)
			return
		}
		realtime.SSEHandler(h.hub, "room:"+code, 15*time.Second)(w, r)
	}
}

func (h *Handler) issueRoomToken(c *core.Context, code, displayName string) (string, error) {
	p := auth.Principal{
		ID:         code + ":" + displayName,
		AuthMethod: "jwt",
		Metadata: map[string]any{
			"room": code,
			"name": displayName,
		},
	}
	return h.tokens.IssueAccessToken(c.Context(), p, 24*time.Hour)
}

func (h *Handler) authorizeRoom(c *core.Context) (string, string, error) {
	code := strings.ToUpper(strings.TrimSpace(c.Param("code")))
	token := strings.TrimSpace(c.Query("token"))
	if token == "" {
		hdr := c.Header("Authorization")
		if strings.HasPrefix(hdr, "Bearer ") {
			token = strings.TrimSpace(strings.TrimPrefix(hdr, "Bearer "))
		}
	}
	if token == "" {
		return "", "", &core.Error{Status: http.StatusUnauthorized, Message: "Room token required"}
	}

	p, err := h.tokens.Verify(c.Context(), auth.Credential{Scheme: "bearer", Raw: token})
	if err != nil {
		return "", "", &core.Error{Status: http.StatusUnauthorized, Message: "Invalid or expired room token"}
	}
	roomClaim, _ := p.Metadata["room"].(string)
	if roomClaim != code {
		return "", "", &core.Error{Status: http.StatusForbidden, Message: "Token does not match room"}
	}
	nameClaim, _ := p.Metadata["name"].(string)
	if nameClaim == "" {
		nameClaim = "Anonymous"
	}
	return code, nameClaim, nil
}

// RegisterRoutes mounts the chat REST and SSE endpoints onto r.
func RegisterRoutes(r router.Router[core.HandlerFunc], h *Handler) {
	r.Prefix("/api/rooms", func(rooms router.Router[core.HandlerFunc]) {
		rooms.Handle("/", router.Methods(router.MethodHandlers{Post: h.CreateRoom}))
		rooms.Handle("/{code}/join", router.Methods(router.MethodHandlers{Post: h.JoinRoom}))
		rooms.Handle("/{code}/messages", router.Methods(router.MethodHandlers{Get: h.ListMessages, Post: h.PostMessage}))
		rooms.Handle("/{code}/stream", router.Methods(router.MethodHandlers{Get: h.Stream}))
	})
}
