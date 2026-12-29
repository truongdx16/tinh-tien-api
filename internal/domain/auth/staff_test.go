package auth_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"tinh-tien-api/internal/domain/auth"
)

func newStaffService(t *testing.T) (svc *auth.Service, ownerID string) {
	t.Helper()
	svc = auth.NewService(auth.NewRepository(setupTestDB(t)), "test-secret", time.Hour)
	owner, err := svc.CreateUser(auth.CreateUserRequest{
		Username: "owner", Password: "owner123", FullName: "Chủ", Role: auth.RoleOwner,
	})
	if err != nil {
		t.Fatalf("create owner: %v", err)
	}
	return svc, owner.ID.String()
}

func ptr[T any](v T) *T { return &v }

func TestAddUserChecksInput(t *testing.T) {
	svc, _ := newStaffService(t)
	valid := auth.CreateUserRequest{Username: "lan", Password: "secret1", FullName: "Lan"}
	tests := map[string]struct {
		change func(*auth.CreateUserRequest)
		want   error
	}{
		"blank username": {func(r *auth.CreateUserRequest) { r.Username = "  " }, auth.ErrIncompleteUser},
		"blank name":     {func(r *auth.CreateUserRequest) { r.FullName = "" }, auth.ErrIncompleteUser},
		"short password": {func(r *auth.CreateUserRequest) { r.Password = "12345" }, auth.ErrWeakPassword},
		"unknown role":   {func(r *auth.CreateUserRequest) { r.Role = "admin" }, auth.ErrInvalidRole},
		"username taken": {func(r *auth.CreateUserRequest) { r.Username = "owner" }, auth.ErrUsernameTaken},
		"valid":          {func(*auth.CreateUserRequest) {}, nil},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			req := valid
			tt.change(&req)
			user, err := svc.AddUser(req)
			if !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
			if err == nil && (user.Role != auth.RoleStaff || !user.Active) {
				t.Errorf("new account = %s active %v, want active staff", user.Role, user.Active)
			}
		})
	}
}

func TestLastOwnerStays(t *testing.T) {
	svc, ownerID := newStaffService(t)
	for name, req := range map[string]auth.UpdateUserRequest{
		"lock":   {Active: ptr(false)},
		"demote": {Role: ptr(auth.RoleStaff)},
	} {
		if _, err := svc.UpdateUser(ownerID, req); !errors.Is(err, auth.ErrLastOwner) {
			t.Errorf("%s: err = %v, want ErrLastOwner", name, err)
		}
	}

	if _, err := svc.AddUser(auth.CreateUserRequest{
		Username: "owner2", Password: "owner123", FullName: "Chủ 2", Role: auth.RoleOwner,
	}); err != nil {
		t.Fatalf("add second owner: %v", err)
	}
	if _, err := svc.UpdateUser(ownerID, auth.UpdateUserRequest{Active: ptr(false)}); err != nil {
		t.Errorf("lock with another owner left: %v", err)
	}
}

func TestLockingAndRoleApplyToOpenSessions(t *testing.T) {
	svc, _ := newStaffService(t)
	staff, err := svc.AddUser(auth.CreateUserRequest{Username: "lan", Password: "secret1", FullName: "Lan"})
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	id := staff.ID.String()
	login, err := svc.Login(auth.LoginRequest{Username: "lan", Password: "secret1"})
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	status := func(h http.Handler) int {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set("Authorization", "Bearer "+login.Token)
		w := httptest.NewRecorder()
		auth.AuthMiddleware(svc)(h).ServeHTTP(w, r)
		return w.Code
	}
	update := func(req auth.UpdateUserRequest) {
		t.Helper()
		if _, err := svc.UpdateUser(id, req); err != nil {
			t.Fatalf("update: %v", err)
		}
	}

	if got := status(ok); got != http.StatusOK {
		t.Fatalf("active staff: %d, want 200", got)
	}
	if got := status(auth.RequireOwner(ok)); got != http.StatusForbidden {
		t.Errorf("staff on an owner route: %d, want 403", got)
	}
	update(auth.UpdateUserRequest{Role: ptr(auth.RoleOwner)})
	if got := status(auth.RequireOwner(ok)); got != http.StatusOK {
		t.Errorf("promoted with the same token: %d, want 200", got)
	}
	update(auth.UpdateUserRequest{Active: ptr(false)})
	if got := status(ok); got != http.StatusUnauthorized {
		t.Errorf("locked with the same token: %d, want 401", got)
	}
}

func TestPasswordResetEndsOpenSessions(t *testing.T) {
	svc, _ := newStaffService(t)
	staff, err := svc.AddUser(auth.CreateUserRequest{Username: "lan", Password: "secret1", FullName: "Lan"})
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	id := staff.ID.String()
	signedIn := func(token string) bool {
		t.Helper()
		claims, err := svc.ParseToken(token)
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		user, err := svc.CurrentUser(claims)
		if err != nil {
			t.Fatalf("current user: %v", err)
		}
		return user != nil
	}
	login := func(password string) string {
		t.Helper()
		resp, err := svc.Login(auth.LoginRequest{Username: "lan", Password: password})
		if err != nil {
			t.Fatalf("login: %v", err)
		}
		return resp.Token
	}

	old := login("secret1")
	if _, err := svc.UpdateUser(id, auth.UpdateUserRequest{FullName: ptr("Lan Anh"), Password: ptr("")}); err != nil {
		t.Fatalf("rename: %v", err)
	}
	if !signedIn(old) {
		t.Error("renaming must not sign out")
	}
	if _, err := svc.UpdateUser(id, auth.UpdateUserRequest{Password: ptr("secret2")}); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if signedIn(old) {
		t.Error("the old session must end with the password reset")
	}
	fresh := login("secret2")
	if !signedIn(fresh) {
		t.Error("the new password must sign in")
	}
	// Changing one's own password keeps the app signed in.
	if err := svc.ChangePassword(id, "secret2", "secret3"); err != nil {
		t.Fatalf("change: %v", err)
	}
	if !signedIn(fresh) {
		t.Error("changing one's own password must not sign out")
	}
	if _, err := svc.UpdateUser(id, auth.UpdateUserRequest{FullName: ptr("  ")}); !errors.Is(err, auth.ErrIncompleteUser) {
		t.Errorf("blank name: err = %v, want ErrIncompleteUser", err)
	}
}

func TestUserEndpoints(t *testing.T) {
	svc, ownerID := newStaffService(t)
	h := auth.NewHandler(svc)

	w := httptest.NewRecorder()
	h.UpdateUser(w, httptest.NewRequest(http.MethodPatch, "/", strings.NewReader(`{"phone":"123"}`)), ownerID)
	if w.Code != http.StatusBadRequest {
		t.Errorf("bad phone: %d, want 400", w.Code)
	}

	w = httptest.NewRecorder()
	h.ListUsers(w, httptest.NewRequest(http.MethodGet, "/", nil))
	var body struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || len(body.Data) != 1 {
		t.Fatalf("list: %v, %s", err, w.Body)
	}
	if body.Data[0]["active"] != true {
		t.Errorf("active = %v, want true", body.Data[0]["active"])
	}
	if _, leaked := body.Data[0]["password_hash"]; leaked {
		t.Error("the password hash must not be returned")
	}
}
