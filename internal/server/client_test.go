package server

import (
	"errors"
	"testing"

	"wobin/internal/client"
)

// client_test.go drives the shared internal/client against the real API
// handlers — this IS the Go CLI's coverage (see docs/decisions.md D-16).

func TestClientFlow(t *testing.T) {
	ts := newTestServer(t)
	secret, u := ts.apiUser(t, "cli@example.com")
	c := client.New(ts.URL, secret)

	// Whoami.
	me, err := c.Whoami()
	if err != nil {
		t.Fatalf("whoami: %v", err)
	}
	if me.Email != u.Email || me.ID != u.ID {
		t.Fatalf("whoami = %+v, want user %+v", me, u)
	}

	// Set + overwrite.
	if err := c.Set("2026-11-05", client.StatusHome); err != nil {
		t.Fatalf("set: %v", err)
	}
	if err := c.Set("2026-11-05", client.StatusOffice); err != nil {
		t.Fatalf("set overwrite: %v", err)
	}
	if err := c.Set("2026-11-06", client.StatusVacation); err != nil {
		t.Fatalf("set second day: %v", err)
	}

	// List.
	days, err := c.List("2026-11-01", "2026-11-30")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(days) != 2 {
		t.Fatalf("list returned %d days, want 2", len(days))
	}
	if days[0].Date != "2026-11-05" || days[0].Status != client.StatusOffice {
		t.Fatalf("overwrite did not stick: %+v", days[0])
	}

	// Bulk range with weekend skipping (Mon..Sun = 5 applied, 2 skipped).
	res, err := c.Bulk(client.BulkRequest{
		Ranges: []client.Range{{From: "2026-12-21", To: "2026-12-27", Status: client.StatusSick}},
	})
	if err != nil {
		t.Fatalf("bulk: %v", err)
	}
	if res.Applied != 5 || res.Skipped != 2 {
		t.Fatalf("bulk = %+v, want applied 5 skipped 2", res)
	}

	// Delete is idempotent.
	if err := c.Delete("2026-11-05"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if err := c.Delete("2026-11-05"); err != nil {
		t.Fatalf("idempotent delete: %v", err)
	}
	days, err = c.List("2026-11-01", "2026-11-30")
	if err != nil {
		t.Fatalf("list after delete: %v", err)
	}
	if len(days) != 1 {
		t.Fatalf("after delete list = %d days, want 1", len(days))
	}
}

func TestClientSurfacesAPIError(t *testing.T) {
	ts := newTestServer(t)
	ts.apiUser(t, "cli@example.com") // ensure the server has a user; we use a bogus token
	c := client.New(ts.URL, "wob_not-a-real-token")

	_, err := c.Whoami()
	if err == nil {
		t.Fatal("whoami with bad token must fail")
	}
	var apiErr *client.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("error is %T, want *client.APIError: %v", err, err)
	}
	if apiErr.Code != "auth" || apiErr.Status != 401 {
		t.Fatalf("APIError = %+v, want code auth status 401", apiErr)
	}

	// A validation error (bad date) surfaces with code "validation".
	secret, _ := ts.apiUser(t, "ok@example.com")
	ok := client.New(ts.URL, secret)
	err = ok.Set("2026-02-31", client.StatusHome)
	if !errors.As(err, &apiErr) || apiErr.Code != "validation" {
		t.Fatalf("set with impossible date = %v, want validation APIError", err)
	}
}
