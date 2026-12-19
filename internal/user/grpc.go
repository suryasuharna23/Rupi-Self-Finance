package user

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	userv1 "github.com/suryasuharna23/rupi/gen/rupi/user/v1"
	"github.com/suryasuharna23/rupi/internal/grpcx"
)

const (
	maxNameLength = 50
	// RetentionAfterDelete is how long a deleted account is kept before purge (SEC-10).
	RetentionAfterDelete = 30 * 24 * time.Hour
)

var statusRules = []grpcx.Rule{{Target: ErrNotFound, Code: codes.NotFound}}

// Eraser deletes the data another service holds about one user.
type Eraser interface {
	DeleteUserData(ctx context.Context, userID string) error
}

// EraserFunc adapts a function to Eraser.
type EraserFunc func(ctx context.Context, userID string) error

func (f EraserFunc) DeleteUserData(ctx context.Context, userID string) error { return f(ctx, userID) }

// Server exposes a Store as UserService.
type Server struct {
	userv1.UnimplementedUserServiceServer
	store *Store
	// onDelete runs before an account is soft-deleted: it erases the user's
	// transactions in the Transaction Service (FR-03).
	onDelete Eraser
}

func NewServer(store *Store, onDelete Eraser) *Server {
	return &Server{store: store, onDelete: onDelete}
}

func (s *Server) Register(srv *grpc.Server) { userv1.RegisterUserServiceServer(srv, s) }

func toProto(u User) *userv1.User {
	return &userv1.User{Id: u.ID, TelegramId: u.TelegramID, DisplayName: u.DisplayName, Timezone: u.Timezone, Onboarded: u.Onboarded}
}

func fromProto(u *userv1.User) User {
	return User{ID: u.GetId(), TelegramID: u.GetTelegramId(), DisplayName: u.GetDisplayName(), Timezone: u.GetTimezone(), Onboarded: u.GetOnboarded()}
}

func (s *Server) GetOrCreateUser(ctx context.Context, in *userv1.GetOrCreateUserRequest) (*userv1.GetOrCreateUserResponse, error) {
	if in.GetTelegramId() <= 0 {
		return nil, grpcx.InvalidArgument("telegram_id must be positive")
	}
	u, created, err := s.store.GetOrCreate(ctx, in.GetTelegramId())
	if err != nil {
		return nil, grpcx.Error(err, statusRules...)
	}
	return &userv1.GetOrCreateUserResponse{User: toProto(u), Created: created}, nil
}

// self checks that the caller (x-user-id) is the user the request is about.
func self(ctx context.Context, userID string) error {
	caller := grpcx.UserID(ctx)
	switch {
	case caller == "":
		return grpcx.Unauthenticated("missing x-user-id")
	case userID == "" || caller != userID:
		return status.Error(codes.PermissionDenied, "x-user-id does not match user_id")
	}
	return nil
}

func (s *Server) GetUser(ctx context.Context, in *userv1.GetUserRequest) (*userv1.GetUserResponse, error) {
	if err := self(ctx, in.GetUserId()); err != nil {
		return nil, err
	}
	u, err := s.store.Get(ctx, in.GetUserId())
	if err != nil {
		return nil, grpcx.Error(err, statusRules...)
	}
	return &userv1.GetUserResponse{User: toProto(u)}, nil
}

func (s *Server) UpdateProfile(ctx context.Context, in *userv1.UpdateProfileRequest) (*userv1.UpdateProfileResponse, error) {
	if err := self(ctx, in.GetUserId()); err != nil {
		return nil, err
	}
	var name, zone *string
	if in.DisplayName != nil {
		n := strings.TrimSpace(in.GetDisplayName())
		if l := utf8.RuneCountInString(n); l < 1 || l > maxNameLength {
			return nil, grpcx.InvalidArgument("display_name must be 1-50 characters")
		}
		name = &n
	}
	if in.Timezone != nil {
		if _, err := time.LoadLocation(in.GetTimezone()); err != nil || in.GetTimezone() == "" {
			return nil, grpcx.InvalidArgument("timezone must be an IANA name such as Asia/Jakarta")
		}
		z := in.GetTimezone()
		zone = &z
	}
	u, err := s.store.UpdateProfile(ctx, in.GetUserId(), name, zone, in.Onboarded)
	if err != nil {
		return nil, grpcx.Error(err, statusRules...)
	}
	return &userv1.UpdateProfileResponse{User: toProto(u)}, nil
}

// DeleteUser erases the user's transactions first and soft-deletes the account
// only when that worked, so a failure can simply be retried.
func (s *Server) DeleteUser(ctx context.Context, in *userv1.DeleteUserRequest) (*userv1.DeleteUserResponse, error) {
	if err := self(ctx, in.GetUserId()); err != nil {
		return nil, err
	}
	if s.onDelete != nil {
		if err := s.onDelete.DeleteUserData(ctx, in.GetUserId()); err != nil {
			slog.ErrorContext(ctx, "erase user data failed", "err", err, "request_id", grpcx.RequestID(ctx))
			return nil, grpcx.Error(err)
		}
	}
	if err := s.store.Delete(ctx, in.GetUserId()); err != nil {
		return nil, grpcx.Error(err, statusRules...)
	}
	return &userv1.DeleteUserResponse{}, nil
}

// PurgeExpired permanently removes accounts deleted before cutoff. Every other
// service erases its own data first through erasers (RPCs, not SQL on its
// tables), then the user row goes. An account whose erasure fails is kept and
// tried again on the next run.
func PurgeExpired(ctx context.Context, store *Store, cutoff time.Time, erasers ...Eraser) (purged int, err error) {
	ids, err := store.ExpiredIDs(ctx, cutoff)
	if err != nil {
		return 0, err
	}
	var errs []error
account:
	for _, id := range ids {
		for _, e := range erasers {
			if err := e.DeleteUserData(ctx, id); err != nil {
				errs = append(errs, err)
				continue account
			}
		}
		if err := store.Remove(ctx, id); err != nil {
			errs = append(errs, err)
			continue
		}
		purged++
	}
	return purged, errors.Join(errs...)
}

// ClientOptions returns the retry policy. All three RPCs give the same result
// when repeated.
func ClientOptions() grpcx.ClientOptions {
	return grpcx.ClientOptions{Idempotent: []string{
		userv1.UserService_GetOrCreateUser_FullMethodName,
		userv1.UserService_GetUser_FullMethodName,
		userv1.UserService_UpdateProfile_FullMethodName,
		userv1.UserService_DeleteUser_FullMethodName,
	}}
}

// Client calls UserService with the methods the conversation code uses.
type Client struct{ c userv1.UserServiceClient }

func NewClient(c userv1.UserServiceClient) *Client { return &Client{c: c} }

func (c *Client) GetOrCreate(ctx context.Context, telegramID int64) (User, bool, error) {
	out, err := c.c.GetOrCreateUser(ctx, &userv1.GetOrCreateUserRequest{TelegramId: telegramID})
	if err != nil {
		return User{}, false, grpcx.Domain(err, statusRules...)
	}
	return fromProto(out.GetUser()), out.GetCreated(), nil
}

// Get reads the user's own profile. ErrNotFound means the account was deleted.
func (c *Client) Get(ctx context.Context, userID string) (User, error) {
	out, err := c.c.GetUser(grpcx.WithUserID(ctx, userID), &userv1.GetUserRequest{UserId: userID})
	if err != nil {
		return User{}, grpcx.Domain(err, statusRules...)
	}
	return fromProto(out.GetUser()), nil
}

func (c *Client) update(ctx context.Context, req *userv1.UpdateProfileRequest) error {
	_, err := c.c.UpdateProfile(grpcx.WithUserID(ctx, req.UserId), req)
	return grpcx.Domain(err, statusRules...)
}

func (c *Client) CompleteOnboarding(ctx context.Context, userID, displayName string) error {
	onboarded := true
	return c.update(ctx, &userv1.UpdateProfileRequest{UserId: userID, DisplayName: &displayName, Onboarded: &onboarded})
}

func (c *Client) SetTimezone(ctx context.Context, userID, timezone string) error {
	return c.update(ctx, &userv1.UpdateProfileRequest{UserId: userID, Timezone: &timezone})
}

func (c *Client) Delete(ctx context.Context, userID string) error {
	_, err := c.c.DeleteUser(grpcx.WithUserID(ctx, userID), &userv1.DeleteUserRequest{UserId: userID})
	return grpcx.Domain(err, statusRules...)
}
