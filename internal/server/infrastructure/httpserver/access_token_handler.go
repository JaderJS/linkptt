package httpserver

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/JaderJS/linkptt/internal/server/application"
	"github.com/JaderJS/linkptt/internal/server/domain"
)

type CreateAccessTokenExecutor interface {
	Execute(
		ctx context.Context,
		command application.CreateAccessTokenCommand,
	) (application.CreateAccessTokenResult, error)
}

type ListAccessTokensExecutor interface {
	Execute(
		ctx context.Context,
		command application.ListAccessTokensCommand,
	) (application.ListAccessTokensResult, error)
}

type RevokeAccessTokenExecutor interface {
	Execute(
		ctx context.Context,
		command application.RevokeAccessTokenCommand,
	) (application.RevokeAccessTokenResult, error)
}

type AccessTokenHandler struct {
	createAccessToken CreateAccessTokenExecutor
	listAccessTokens  ListAccessTokensExecutor
	revokeAccessToken RevokeAccessTokenExecutor
	sessionRegistry   *AccessTokenSessionRegistry
}

func NewAccessTokenHandler(
	createAccessToken CreateAccessTokenExecutor,
	listAccessTokens ListAccessTokensExecutor,
	revokeAccessToken RevokeAccessTokenExecutor,
	sessionRegistry *AccessTokenSessionRegistry,
) (*AccessTokenHandler, error) {
	if createAccessToken == nil ||
		listAccessTokens == nil ||
		revokeAccessToken == nil ||
		sessionRegistry == nil {
		return nil, application.ErrMissingDependency
	}

	return &AccessTokenHandler{
		createAccessToken: createAccessToken,
		listAccessTokens:  listAccessTokens,
		revokeAccessToken: revokeAccessToken,
		sessionRegistry:   sessionRegistry,
	}, nil
}

func (h *AccessTokenHandler) RegisterRoutes(
	mux *http.ServeMux,
	administratorIDs []string,
) {
	adminOnly := RequireAdministrator(administratorIDs)

	mux.Handle(
		"POST /api/v1/access-tokens",
		adminOnly(http.HandlerFunc(h.create)),
	)

	mux.Handle(
		"GET /api/v1/users/{userID}/access-tokens",
		adminOnly(http.HandlerFunc(h.listByUser)),
	)

	mux.Handle(
		"DELETE /api/v1/access-tokens/{tokenID}",
		adminOnly(http.HandlerFunc(h.revoke)),
	)
}

// Request DTO

type createAccessTokenRequest struct {
	UserID    string     `json:"user_id"`
	Name      string     `json:"name"`
	RoomIDs   []string   `json:"room_ids"`
	ExpiresAt *time.Time `json:"expires_at"`
}

// Response DTOs

type createAccessTokenResponse struct {
	ID          string     `json:"id"`
	UserID      string     `json:"user_id"`
	Name        string     `json:"name"`
	Token       string     `json:"token"`
	TokenPrefix string     `json:"token_prefix"`
	CreatedAt   time.Time  `json:"created_at"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
	RoomIDs     []string   `json:"room_ids"`
}

type accessTokenListItemResponse struct {
	ID              string     `json:"id"`
	UserID          string     `json:"user_id"`
	Name            string     `json:"name"`
	TokenPrefix     string     `json:"token_prefix"`
	CreatedByUserID string     `json:"created_by_user_id"`
	CreatedAt       time.Time  `json:"created_at"`
	ExpiresAt       *time.Time `json:"expires_at,omitempty"`
	RevokedAt       *time.Time `json:"revoked_at,omitempty"`
	LastUsedAt      *time.Time `json:"last_used_at,omitempty"`
	RoomIDs         []string   `json:"room_ids"`
	Active          bool       `json:"active"`
}

type listAccessTokensResponse struct {
	UserID string                        `json:"user_id"`
	Tokens []accessTokenListItemResponse `json:"tokens"`
}

func mapAccessTokenListItem(
	item application.AccessTokenListItem,
) accessTokenListItemResponse {
	return accessTokenListItemResponse{
		ID:              item.ID,
		UserID:          item.UserID,
		Name:            item.Name,
		TokenPrefix:     item.TokenPrefix,
		CreatedByUserID: item.CreatedByUserID,
		CreatedAt:       item.CreatedAt.UTC(),
		ExpiresAt:       utcTimePointer(item.ExpiresAt),
		RevokedAt:       utcTimePointer(item.RevokedAt),
		LastUsedAt:      utcTimePointer(item.LastUsedAt),
		RoomIDs:         append([]string{}, item.RoomIDs...),
		Active:          item.Active,
	}
}

func utcTimePointer(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}

	result := value.UTC()
	return &result
}

// POST /api/v1/access-tokens

func (h *AccessTokenHandler) create(
	w http.ResponseWriter,
	r *http.Request,
) {
	var request createAccessTokenRequest

	if !decodeAccessTokenRequest(w, r, &request) {
		return
	}

	identity, ok := application.IdentityFromContext(r.Context())
	if !ok {
		writeAPIError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	result, err := h.createAccessToken.Execute(
		r.Context(),
		application.CreateAccessTokenCommand{
			UserID:          request.UserID,
			Name:            request.Name,
			CreatedByUserID: identity.UserID,
			RoomIDs:         request.RoomIDs,
			ExpiresAt:       request.ExpiresAt,
		},
	)
	if err != nil {
		writeAccessTokenError(w, err)
		return
	}

	writeJSONResponse(
		w,
		http.StatusCreated,
		createAccessTokenResponse{
			ID:          result.ID,
			UserID:      result.UserID,
			Name:        result.Name,
			Token:       result.Token,
			TokenPrefix: result.TokenPrefix,
			CreatedAt:   result.CreatedAt.UTC(),
			ExpiresAt:   utcTimePointer(result.ExpiresAt),
			RoomIDs:     append([]string{}, result.RoomIDs...),
		},
	)
}

// GET /api/v1/users/{userID}/access-tokens

func (h *AccessTokenHandler) listByUser(
	w http.ResponseWriter,
	r *http.Request,
) {
	userID := strings.TrimSpace(r.PathValue("userID"))
	if userID == "" {
		writeAPIError(w, http.StatusBadRequest, "invalid_user_id")
		return
	}

	result, err := h.listAccessTokens.Execute(
		r.Context(),
		application.ListAccessTokensCommand{
			UserID: userID,
		},
	)
	if err != nil {
		writeAccessTokenError(w, err)
		return
	}

	response := listAccessTokensResponse{
		UserID: result.UserID,
		Tokens: make(
			[]accessTokenListItemResponse,
			0,
			len(result.Tokens),
		),
	}

	for _, item := range result.Tokens {
		response.Tokens = append(
			response.Tokens,
			mapAccessTokenListItem(item),
		)
	}

	writeJSONResponse(w, http.StatusOK, response)
}

// DELETE /api/v1/access-tokens/{tokenID}

func (h *AccessTokenHandler) revoke(
	w http.ResponseWriter,
	r *http.Request,
) {
	tokenID := strings.TrimSpace(r.PathValue("tokenID"))
	if tokenID == "" {
		writeAPIError(w, http.StatusBadRequest, "invalid_token_id")
		return
	}

	_, err := h.revokeAccessToken.Execute(
		r.Context(),
		application.RevokeAccessTokenCommand{
			TokenID: tokenID,
		},
	)
	if err != nil {
		writeAccessTokenError(w, err)
		return
	}

	// A revogação foi confirmada no caso de uso.
	// Agora encerramos todas as conexões WebSocket associadas ao token.
	h.sessionRegistry.CancelSessions(tokenID)

	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

// Helpers

func decodeAccessTokenRequest(
	w http.ResponseWriter,
	r *http.Request,
	destination any,
) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(destination); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request")
		return false
	}

	var extra any

	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		writeAPIError(w, http.StatusBadRequest, "invalid_request")
		return false
	}

	return true
}

func writeAccessTokenError(
	w http.ResponseWriter,
	err error,
) {
	switch {
	case errors.Is(err, application.ErrAccessTokenNotFound):
		writeAPIError(
			w,
			http.StatusNotFound,
			"access_token_not_found",
		)

	case errors.Is(err, application.ErrAccessTokenAlreadyExists),
		errors.Is(err, application.ErrAccessTokenStateConflict):
		writeAPIError(
			w,
			http.StatusConflict,
			"access_token_conflict",
		)

	case errors.Is(err, application.ErrAccessTokenRoomsUnavailable):
		writeAPIError(
			w,
			http.StatusUnprocessableEntity,
			"access_token_rooms_unavailable",
		)

	case errors.Is(err, application.ErrInvalidCommand),
		errors.Is(err, domain.ErrInvalidUserID),
		errors.Is(err, domain.ErrInvalidAccessTokenID),
		errors.Is(err, domain.ErrInvalidAccessTokenName),
		errors.Is(err, domain.ErrInvalidAccessTokenRooms),
		errors.Is(err, domain.ErrInvalidTime):
		writeAPIError(
			w,
			http.StatusBadRequest,
			"invalid_request",
		)

	case errors.Is(err, context.Canceled),
		errors.Is(err, context.DeadlineExceeded):
		writeAPIError(
			w,
			http.StatusRequestTimeout,
			"request_timeout",
		)

	default:
		writeAPIError(
			w,
			http.StatusInternalServerError,
			"internal_error",
		)
	}
}
