package ociregistry

import (
	"net/http"

	"github.com/distribution/distribution/v3/registry/auth"

	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/ociregistrytoken"
)

const authName = "nuon"

type accessController struct {
	signer *ociregistrytoken.Signer
}

func (a *accessController) Authorized(r *http.Request, access ...auth.Access) (*auth.Grant, error) {
	_, password, ok := r.BasicAuth()
	if !ok {
		return nil, challenge{"authentication required"}
	}
	claims, err := a.signer.Verify(password)
	if err != nil {
		return nil, challenge{err.Error()}
	}

	grant := &auth.Grant{User: auth.UserInfo{Name: ociregistrytoken.Username}}
	for _, req := range access {
		if req.Type != "repository" || !claims.Allows(req.Name, req.Action) {
			return nil, challenge{"token does not allow " + req.Action + " on " + req.Name}
		}
		grant.Resources = append(grant.Resources, req.Resource)
	}
	return grant, nil
}

type challenge struct {
	reason string
}

func (c challenge) Error() string {
	return c.reason
}

func (c challenge) SetHeaders(_ *http.Request, w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", `Basic realm="nuon"`)
}
