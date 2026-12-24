package server

import (
	"fmt"
	"testing"
)

func TestAutoSeatInvitation(t *testing.T) {
	a := newReviewOrg(t, "autolimit", 1)
	ctx := t.Context()
	a.request("PUT", fmt.Sprintf("/v1/me/subscription/auto-seats?organization=%d", a.org), `{"enabled":true}`, 200)
	a.invite("addmember@example.invalid")
	for range 2 {
		a.request("POST", a.path+"/accept", "", 202)
	}
	n, _, err := a.models.BillableMembers(ctx, a.u.ID, a.org, "business")
	if err != nil || n != 1 {
		t.Fatal("early access")
	}
	c, err := a.models.DueChange(ctx)
	if err != nil || c.Seats != 2 || c.Sub != a.sub {
		t.Fatal("missing seat request", err)
	}
	a.request("POST", a.path+"/accept", "", 202)
	a.applyNow("more", "active", 2, 1)
	c, err = a.models.DueChange(ctx)
	if err != nil || c.Sub != "" {
		t.Fatal("seat released before acceptance")
	}
	a.request("POST", a.path+"/accept", "", 200)
	a.request("POST", a.path+"/accept", "", 404)
	n, _, err = a.models.BillableMembers(ctx, a.u.ID, a.org, "business")
	if err != nil || n != 2 {
		t.Fatal("membership")
	}
}
