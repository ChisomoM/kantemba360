package wiring

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

type member struct {
	ID       string `json:"id"`
	Email    string `json:"email"`
	Phone    string `json:"phone"`
	Role     string `json:"role"`
	IsActive bool   `json:"is_active"`
	Invited  bool   `json:"invited"`
	IsYou    bool   `json:"is_you"`
}

// TestStaff: an owner adds a staff member, who sets a password from the
// link and can then do daily work but not owner work. Role changes and
// switching someone off take effect at once, and the shop always keeps an
// owner.
func TestStaff(t *testing.T) {
	base, c, mail, _ := setupIntegration(t)
	code, env := signup(c, "Team Shop", "team-shop", "owner@team.test", "0977000111")
	if code != http.StatusCreated {
		t.Fatalf("signup: %d %s", code, env.Message)
	}
	owner := bearer(decode[struct{ Session session }](t, env.Data).Session.AccessToken)

	code, env = c.do(http.MethodPost, "/api/v1/staff", map[string]any{
		"first_name": " Chanda ", "email": "Chanda@Team.test", "phone": "0966123456",
	}, owner)
	if code != http.StatusCreated {
		t.Fatalf("add: %d %s", code, env.Message)
	}
	added := decode[struct {
		Member     member `json:"member"`
		InviteLink string `json:"invite_link"`
	}](t, env.Data)
	m := added.Member
	if m.Role != "staff" || m.Email != "chanda@team.test" || m.Phone != "+260966123456" || !m.Invited || m.IsYou {
		t.Fatalf("member: %+v", m)
	}
	if !strings.Contains(mail.last, "added you to Team Shop") || !strings.Contains(mail.last, added.InviteLink) {
		t.Fatalf("invite mail: %q", mail.last)
	}

	// Same email or phone again is refused.
	if code, _ := c.do(http.MethodPost, "/api/v1/staff", map[string]any{"first_name": "X", "email": "chanda@team.test"}, owner); code != http.StatusConflict {
		t.Fatalf("duplicate email: %d", code)
	}
	if code, _ := c.do(http.MethodPost, "/api/v1/staff", map[string]any{"first_name": "X", "email": "x@team.test", "phone": "+260966123456"}, owner); code != http.StatusConflict {
		t.Fatalf("duplicate phone: %d", code)
	}

	// Before setting a password they can't sign in.
	shopHeader := map[string]string{"X-Tenant": "team-shop"}
	login := func(email, pw string) (int, envelope) {
		return c.do(http.MethodPost, "/api/v1/auth/login", map[string]string{"email": email, "password": pw}, shopHeader)
	}
	if code, _ := login("chanda@team.test", "any-guess-123"); code != http.StatusUnauthorized {
		t.Fatalf("login before invite: %d", code)
	}
	u, _ := url.Parse(added.InviteLink)
	if code, env := c.do(http.MethodPost, "/api/v1/auth/reset-password",
		map[string]string{"token": u.Query().Get("token"), "new_password": "chanda-pass-1"}, nil); code != http.StatusOK {
		t.Fatalf("set password: %d %s", code, env.Message)
	}
	code, env = login("chanda@team.test", "chanda-pass-1")
	if code != http.StatusOK {
		t.Fatalf("staff login: %d %s", code, env.Message)
	}
	staff := bearer(decode[session](t, env.Data).AccessToken)

	// Staff can see the team, orders and chats, and answer, but not manage the team or catalogue.
	for _, p := range []string{"/api/v1/staff", "/api/v1/orders", "/api/v1/conversations"} {
		if code, env := c.do(http.MethodGet, p, nil, staff); code != http.StatusOK {
			t.Fatalf("staff GET %s: %d %s", p, code, env.Message)
		}
	}
	if code, _ := c.do(http.MethodPost, "/api/v1/staff", map[string]any{"first_name": "Y", "email": "y@team.test"}, staff); code != http.StatusForbidden {
		t.Fatalf("staff adding: %d", code)
	}
	if code, _ := c.do(http.MethodPost, "/api/v1/categories", map[string]any{"name": "Drinks"}, staff); code != http.StatusForbidden {
		t.Fatalf("staff catalogue: %d", code)
	}
	var grants int64
	base.DB.Raw(`SELECT count(*) FROM role_permissions rp JOIN roles r ON r.id = rp.role_id
		JOIN permissions p ON p.id = rp.permission_id
		WHERE r.slug = 'staff' AND p.code IN ('orders.manage','conversations.reply')`).Scan(&grants)
	if grants < 2 {
		t.Fatalf("staff grants: %d", grants)
	}

	// The owner can't demote or remove themselves while they are the only owner.
	code, env = c.do(http.MethodGet, "/api/v1/staff", nil, owner)
	team := decode[[]member](t, env.Data)
	if len(team) != 2 || !team[0].IsYou || team[0].Invited {
		t.Fatalf("team: %+v", team)
	}
	ownerID := team[0].ID
	if code, _ := c.do(http.MethodPut, "/api/v1/staff/"+ownerID, map[string]any{"role": "staff"}, owner); code != http.StatusConflict {
		t.Fatalf("self demote: %d", code)
	}
	if code, _ := c.do(http.MethodDelete, "/api/v1/staff/"+ownerID, nil, owner); code != http.StatusConflict {
		t.Fatalf("self remove: %d", code)
	}
	if code, _ := c.do(http.MethodPut, "/api/v1/staff/"+m.ID, map[string]any{"role": "boss"}, owner); code != http.StatusBadRequest {
		t.Fatalf("bad role: %d", code)
	}

	// Promote Chanda: the same token now has owner rights.
	if code, env := c.do(http.MethodPut, "/api/v1/staff/"+m.ID, map[string]any{"role": "owner"}, owner); code != http.StatusOK {
		t.Fatalf("promote: %d %s", code, env.Message)
	}
	if code, env := c.do(http.MethodPost, "/api/v1/categories", map[string]any{"name": "Drinks"}, staff); code != http.StatusCreated {
		t.Fatalf("promoted catalogue: %d %s", code, env.Message)
	}
	// With two owners, the first may now step down; Chanda then can't be turned off.
	if code, env := c.do(http.MethodPut, "/api/v1/staff/"+ownerID, map[string]any{"is_active": false}, staff); code != http.StatusOK {
		t.Fatalf("turn off first owner: %d %s", code, env.Message)
	}
	if code, _ := c.do(http.MethodGet, "/api/v1/staff", nil, owner); code != http.StatusForbidden {
		t.Fatalf("turned-off token still works: %d", code)
	}
	if code, _ := login("owner@team.test", "correct-horse-1"); code != http.StatusUnauthorized {
		t.Fatalf("turned-off login: %d", code)
	}
	if code, _ := c.do(http.MethodPost, "/api/v1/staff/"+ownerID+"/invite", nil, staff); code != http.StatusConflict {
		t.Fatalf("invite inactive: %d", code)
	}

	// Turn them back on, then remove them; their old refresh token is dead.
	if code, _ := c.do(http.MethodPut, "/api/v1/staff/"+ownerID, map[string]any{"is_active": true}, staff); code != http.StatusOK {
		t.Fatalf("turn on: %d", code)
	}
	if code, env := c.do(http.MethodPost, "/api/v1/staff/"+ownerID+"/invite", nil, staff); code != http.StatusOK || !strings.Contains(string(env.Data), "reset-password?token=") {
		t.Fatalf("reinvite: %d %s", code, env.Data)
	}
	if code, env := c.do(http.MethodDelete, "/api/v1/staff/"+ownerID, nil, staff); code != http.StatusOK {
		t.Fatalf("remove: %d %s", code, env.Message)
	}
	code, env = c.do(http.MethodGet, "/api/v1/staff", nil, staff)
	if team := decode[[]member](t, env.Data); code != http.StatusOK || len(team) != 1 || !team[0].IsYou {
		t.Fatalf("after remove: %d %+v", code, team)
	}
	// The removed owner's email is free to use again.
	if code, env := c.do(http.MethodPost, "/api/v1/staff", map[string]any{"first_name": "Mutale", "email": "owner@team.test"}, staff); code != http.StatusCreated {
		t.Fatalf("re-add: %d %s", code, env.Message)
	}
}
