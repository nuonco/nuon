package handlers

import (
	"net/http"
	"testing"

	"go.uber.org/zap"

	"github.com/nuonco/nuon/services/dashboard-ui/server/internal"
)

const (
	accountNoJourney    = `{"id":"acc1","user_journeys":[{"name":"evaluation","steps":[{"name":"a","complete":false}]}]}`
	accountFirstRunOpen = `{"id":"acc1","user_journeys":[{"name":"first_run","steps":[{"name":"start","complete":true},{"name":"connect","complete":false}]}]}`
	accountFirstRunDone = `{"id":"acc1","user_journeys":[{"name":"first_run","steps":[{"name":"start","complete":true},{"name":"connect","complete":true}]}]}`
	oneOffer            = `[{"id":"oso1","org_id":"orgabc123","org_name":"acme"}]`
	oneOrg              = `[{"id":"orgabc123","name":"acme"}]`
)

func TestRootHandle(t *testing.T) {
	tests := []struct {
		name      string
		firstRun  bool
		orgCookie string
		orgs      string
		orgsSeq   []string
		offers    string
		byoc      bool
		account   func(http.ResponseWriter, *http.Request)
		want      string
	}{
		{name: "new sign-up with no org", orgs: `[]`, offers: `[]`, want: "/onboarding"},
		{name: "new BYOC sign-up with no org", byoc: true, orgs: `[]`, offers: `[]`, want: "/byoc-setup"},
		{name: "signup offer comes before onboarding", orgs: `[]`, offers: oneOffer, want: "/join"},
		{name: "signup offer comes before BYOC setup", byoc: true, orgs: `[]`, offers: oneOffer, want: "/join"},
		{name: "invite accepted on the first read", orgsSeq: []string{`[]`, oneOrg}, want: "/orgabc123"},
		{name: "flag off ignores an open first_run", orgs: oneOrg, account: jsonResponse(http.StatusOK, accountFirstRunOpen), want: "/orgabc123"},
		{name: "flag off trusts the org cookie", orgCookie: "orgabc123", want: "/orgabc123"},
		{name: "open first_run still lands on the org", firstRun: true, orgs: oneOrg, account: jsonResponse(http.StatusOK, accountFirstRunOpen), want: "/orgabc123"},
		{name: "open first_run with an org cookie lands on the org", firstRun: true, orgCookie: "orgabc123", account: jsonResponse(http.StatusOK, accountFirstRunOpen), want: "/orgabc123"},
		{name: "finished or skipped", firstRun: true, orgs: oneOrg, account: jsonResponse(http.StatusOK, accountFirstRunDone), want: "/orgabc123"},
		{name: "finished via org cookie", firstRun: true, orgCookie: "orgabc123", account: jsonResponse(http.StatusOK, accountFirstRunDone), want: "/orgabc123"},
		{name: "existing user without first_run", firstRun: true, orgs: oneOrg, account: jsonResponse(http.StatusOK, accountNoJourney), want: "/orgabc123"},
		{name: "account lookup fails", firstRun: true, orgCookie: "orgabc123", account: jsonResponse(http.StatusInternalServerError, `{"error":"boom"}`), want: "/orgabc123"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakeCtlAPI{account: tt.account}
			if len(tt.orgsSeq) > 0 {
				var n int
				fake.orgs = func(w http.ResponseWriter, r *http.Request) {
					body := tt.orgsSeq[n]
					if n < len(tt.orgsSeq)-1 {
						n++
					}
					jsonResponse(http.StatusOK, body)(w, r)
				}
			} else if tt.orgs != "" {
				fake.orgs = jsonResponse(http.StatusOK, tt.orgs)
			}
			if tt.offers != "" {
				fake.offers = jsonResponse(http.StatusOK, tt.offers)
			}
			api := fake.start(t)
			h := NewRootHandler(&internal.Config{APIUrl: api.URL, OnboardingFirstRun: tt.firstRun, IsBYOC: tt.byoc}, zap.NewNop())

			cookies := []*http.Cookie{authed()}
			if tt.orgCookie != "" {
				cookies = append(cookies, &http.Cookie{Name: orgCookie, Value: tt.orgCookie})
			}
			rec := serve(t, h.RegisterRoutes, "/", cookies...)

			if rec.Code != http.StatusFound {
				t.Fatalf("status = %d, want 302", rec.Code)
			}
			if got := rec.Header().Get("Location"); got != tt.want {
				t.Errorf("Location = %q, want %q", got, tt.want)
			}
		})
	}
}
