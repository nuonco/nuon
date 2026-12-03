package docs

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/getkin/kin-openapi/openapi2"
	"github.com/gin-gonic/gin"

	"github.com/nuonco/nuon/services/ctl-api/docs/admin"
	"github.com/nuonco/nuon/services/ctl-api/docs/public"
	"github.com/nuonco/nuon/services/ctl-api/docs/runner"
)

func (d *Docs) loadOAPI2Spec() (*openapi2.T, error) {
	spec := public.SwaggerInfo.ReadDoc()
	byts := []byte(spec)

	var doc openapi2.T
	err := json.Unmarshal(byts, &doc)
	if err != nil {
		return nil, fmt.Errorf("unable to convert open api spec to json: %w", err)
	}

	addSpecTags(&doc)
	return &doc, nil
}

func (d *Docs) getOAPI2PublicSpec(ctx *gin.Context) {
	doc, err := d.loadOAPI2Spec()
	if err != nil {
		ctx.Error(err)
		return
	}

	addAuthorization(doc, ctx)
	ctx.JSON(http.StatusOK, doc)
}

func (d *Docs) loadOAPI2AdminSpec() (*openapi2.T, error) {
	spec := admin.SwaggerInfoadmin.ReadDoc()
	byts := []byte(spec)

	var doc openapi2.T
	err := json.Unmarshal(byts, &doc)
	if err != nil {
		return nil, fmt.Errorf("unable to convert open api spec to json: %w", err)
	}
	addSpecTags(&doc)

	return &doc, nil
}

func (d *Docs) getOAPI2AdminSpec(ctx *gin.Context) {
	doc, err := d.loadOAPI2AdminSpec()
	if err != nil {
		ctx.Error(err)
		return
	}

	ctx.JSON(http.StatusOK, doc)
}

func (d *Docs) loadOAPI2RunnerSpec() (*openapi2.T, error) {
	spec := runner.SwaggerInforunner.ReadDoc()
	byts := []byte(spec)

	var doc openapi2.T
	err := json.Unmarshal(byts, &doc)
	if err != nil {
		return nil, fmt.Errorf("unable to convert runner open api spec to json: %w", err)
	}

	addSpecTags(&doc)

	return &doc, nil
}

func (d *Docs) getOAPI2RunnerSpec(ctx *gin.Context) {
	doc, err := d.loadOAPI2RunnerSpec()
	if err != nil {
		ctx.Error(err)
		return
	}

	addAuthorization(doc, ctx)
	ctx.JSON(http.StatusOK, doc)
}

// LoadPublicOAPI2Spec loads the public Swagger 2.0 spec without requiring a server context
// This is used for offline spec generation
func LoadPublicOAPI2Spec() (*openapi2.T, error) {
	spec := public.SwaggerInfo.ReadDoc()
	byts := []byte(spec)

	var doc openapi2.T
	err := json.Unmarshal(byts, &doc)
	if err != nil {
		return nil, fmt.Errorf("unable to convert open api spec to json: %w", err)
	}

	addSpecTags(&doc)
	return &doc, nil
}
