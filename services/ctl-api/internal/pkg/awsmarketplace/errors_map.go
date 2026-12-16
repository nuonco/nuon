package awsmarketplace

import (
	"errors"

	catalogtypes "github.com/aws/aws-sdk-go-v2/service/marketplacecatalog/types"
)

func IsNotFound(err error) bool {
	var missing *catalogtypes.ResourceNotFoundException
	return errors.As(err, &missing)
}
