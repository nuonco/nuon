package service

import (
	"errors"
	"fmt"
	"testing"

	catalogtypes "github.com/aws/aws-sdk-go-v2/service/marketplacecatalog/types"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
)

func TestMarketplaceCatalogError(t *testing.T) {
	wrap := func(err error) error { return fmt.Errorf("unable to start change set: %w", err) }

	var conflict stderr.ErrConflict
	require.ErrorAs(t, marketplaceCatalogError(wrap(&catalogtypes.ResourceInUseException{})), &conflict)

	var user stderr.ErrUser
	require.ErrorAs(t, marketplaceCatalogError(wrap(&catalogtypes.ValidationException{})), &user)

	var notFound stderr.ErrNotFound
	require.ErrorAs(t, marketplaceCatalogError(wrap(&catalogtypes.ResourceNotFoundException{})), &notFound)

	other := wrap(errors.New("boom"))
	require.Equal(t, other, marketplaceCatalogError(other))
}
