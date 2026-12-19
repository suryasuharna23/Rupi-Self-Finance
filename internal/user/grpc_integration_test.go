//go:build integration

package user_test

import (
	"context"
	"errors"
	"net"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	userv1 "github.com/suryasuharna23/rupi/gen/rupi/user/v1"
	"github.com/suryasuharna23/rupi/internal/grpcx"
	"github.com/suryasuharna23/rupi/internal/storage/storagetest"
	"github.com/suryasuharna23/rupi/internal/user"
)

type recorder struct {
	mu   sync.Mutex
	ids  []string
	fail map[string]bool
}

func (r *recorder) DeleteUserData(_ context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ids = append(r.ids, id)
	if r.fail[id] {
		return errors.New("downstream unavailable")
	}
	return nil
}

func startUserServer(t *testing.T, eraser user.Eraser) (userv1.UserServiceClient, *user.Client) {
	t.Helper()
	lis := bufconn.Listen(1 << 20)
	srv, _ := grpcx.NewServer(grpcx.ServerOptions{})
	user.NewServer(user.NewStore(storagetest.DB(t)), eraser).Register(srv)
	go srv.Serve(lis)
	t.Cleanup(srv.Stop)
	conn, err := grpc.NewClient("passthrough:///bufnet", grpcx.DialOptions(user.ClientOptions(),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }))...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	raw := userv1.NewUserServiceClient(conn)
	return raw, user.NewClient(raw)
}

// Many first messages from the same person may arrive at once (RUPI-205).
func TestGetOrCreateUserIsSafeConcurrently(t *testing.T) {
	c, _ := startUserServer(t, nil)
	const telegramID = 987654321
	const callers = 20
	ids := make(chan string, callers)
	created := make(chan bool, callers)
	var wg sync.WaitGroup
	for range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out, err := c.GetOrCreateUser(context.Background(), &userv1.GetOrCreateUserRequest{TelegramId: telegramID})
			if err != nil {
				t.Errorf("GetOrCreateUser: %v", err)
				return
			}
			ids <- out.User.Id
			created <- out.Created
		}()
	}
	wg.Wait()
	close(ids)
	close(created)
	seen := map[string]bool{}
	for id := range ids {
		seen[id] = true
	}
	if len(seen) != 1 {
		t.Errorf("got %d different user ids, want 1: %v", len(seen), seen)
	}
	n := 0
	for c := range created {
		if c {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d callers saw created=true, want exactly 1", n)
	}
	if _, err := c.GetOrCreateUser(context.Background(), &userv1.GetOrCreateUserRequest{TelegramId: 0}); status.Code(err) != codes.InvalidArgument {
		t.Errorf("telegram_id 0: got %v", err)
	}
}

func TestUpdateProfileValidatesAndChecksCaller(t *testing.T) {
	c, client := startUserServer(t, nil)
	id := storagetest.NewUser(t)
	ctx := grpcx.WithUserID(context.Background(), id)
	str := func(s string) *string { return &s }

	for name, req := range map[string]*userv1.UpdateProfileRequest{
		"empty name":   {UserId: id, DisplayName: str("  ")},
		"long name":    {UserId: id, DisplayName: str(string(make([]byte, 51)))},
		"bad timezone": {UserId: id, Timezone: str("Mars/Olympus")},
	} {
		if _, err := c.UpdateProfile(ctx, req); status.Code(err) != codes.InvalidArgument {
			t.Errorf("%s: got %v, want INVALID_ARGUMENT", name, err)
		}
	}
	if _, err := c.UpdateProfile(context.Background(), &userv1.UpdateProfileRequest{UserId: id, DisplayName: str("Budi")}); status.Code(err) != codes.Unauthenticated {
		t.Errorf("no caller: got %v, want UNAUTHENTICATED", err)
	}
	other := storagetest.NewUser(t)
	if _, err := c.UpdateProfile(grpcx.WithUserID(context.Background(), other), &userv1.UpdateProfileRequest{UserId: id, DisplayName: str("Budi")}); status.Code(err) != codes.PermissionDenied {
		t.Errorf("other caller: got %v, want PERMISSION_DENIED", err)
	}

	if err := client.CompleteOnboarding(context.Background(), id, "Budi"); err != nil {
		t.Fatal(err)
	}
	if err := client.SetTimezone(context.Background(), id, "Asia/Makassar"); err != nil {
		t.Fatal(err)
	}
	out, err := c.UpdateProfile(ctx, &userv1.UpdateProfileRequest{UserId: id}) // no fields: nothing changes
	if err != nil {
		t.Fatal(err)
	}
	if u := out.User; u.DisplayName != "Budi" || u.Timezone != "Asia/Makassar" || !u.Onboarded {
		t.Errorf("profile = %+v", u)
	}
}

func TestDeleteUserErasesTransactionsFirst(t *testing.T) {
	rec := &recorder{fail: map[string]bool{}}
	_, client := startUserServer(t, rec)
	ctx := context.Background()

	failing := storagetest.NewUser(t)
	rec.fail[failing] = true
	if err := client.Delete(ctx, failing); err == nil {
		t.Fatal("delete should fail when erasing data fails")
	}
	// The account must still be active so the user can retry.
	if err := client.SetTimezone(ctx, failing, "Asia/Jakarta"); err != nil {
		t.Errorf("account was deleted although erasure failed: %v", err)
	}

	ok := storagetest.NewUser(t)
	if err := client.Delete(ctx, ok); err != nil {
		t.Fatal(err)
	}
	if err := client.SetTimezone(ctx, ok, "Asia/Jakarta"); !errors.Is(err, user.ErrNotFound) {
		t.Errorf("after delete: got %v, want ErrNotFound", err)
	}
}

func TestPurgeExpiredUsesErasersNotCrossSchemaSQL(t *testing.T) {
	ctx := context.Background()
	db := storagetest.DB(t)
	store := user.NewStore(db)
	gone, kept, broken := storagetest.NewUser(t), storagetest.NewUser(t), storagetest.NewUser(t)
	for _, id := range []string{gone, broken} {
		if _, err := db.Exec(ctx, `UPDATE user_svc.users SET deleted_at = $2 WHERE id = $1`, id, time.Now().Add(-31*24*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	// The tests share one database: do not leave an expired account behind
	// for the purge test in store_integration_test.go to count.
	t.Cleanup(func() { db.Exec(ctx, `DELETE FROM user_svc.users WHERE id = $1`, broken) })
	rec := &recorder{fail: map[string]bool{broken: true}}
	n, err := user.PurgeExpired(ctx, store, time.Now().Add(-user.RetentionAfterDelete), rec)
	if err == nil {
		t.Error("want the erasure failure reported")
	}
	if n != 1 {
		t.Errorf("purged %d, want 1", n)
	}
	exists := func(id string) bool {
		var c int
		if err := db.QueryRow(ctx, `SELECT count(*) FROM user_svc.users WHERE id = $1`, id).Scan(&c); err != nil {
			t.Fatal(err)
		}
		return c == 1
	}
	if exists(gone) || !exists(kept) || !exists(broken) {
		t.Errorf("rows after purge: gone=%v kept=%v broken=%v, want false true true", exists(gone), exists(kept), exists(broken))
	}
}

// The web app reads the profile on every request and treats NOT_FOUND as
// "this login is over" (RUPI-501).
func TestGetUserIsForTheCallerAndNotFoundAfterDelete(t *testing.T) {
	c, client := startUserServer(t, nil)
	ctx := context.Background()
	id := storagetest.NewUser(t)
	if err := client.CompleteOnboarding(ctx, id, "Budi"); err != nil {
		t.Fatal(err)
	}
	if err := client.SetTimezone(ctx, id, "Asia/Makassar"); err != nil {
		t.Fatal(err)
	}

	got, err := client.Get(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != id || got.DisplayName != "Budi" || got.Timezone != "Asia/Makassar" || !got.Onboarded {
		t.Errorf("profile = %+v", got)
	}

	// Only the user can read their own profile.
	other := storagetest.NewUser(t)
	if _, err := c.GetUser(grpcx.WithUserID(ctx, other), &userv1.GetUserRequest{UserId: id}); status.Code(err) != codes.PermissionDenied {
		t.Errorf("another caller: got %v, want PERMISSION_DENIED", err)
	}
	if _, err := c.GetUser(ctx, &userv1.GetUserRequest{UserId: id}); status.Code(err) != codes.Unauthenticated {
		t.Errorf("no caller: got %v, want UNAUTHENTICATED", err)
	}

	if err := client.Delete(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Get(ctx, id); !errors.Is(err, user.ErrNotFound) {
		t.Errorf("after delete: got %v, want ErrNotFound", err)
	}
}
