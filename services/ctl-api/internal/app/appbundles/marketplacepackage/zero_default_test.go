package marketplacepackage

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestQuoteZeroDefaults(t *testing.T) {
	in := "Parameters:\n  First:\n    Type: Number\n    Default: 0\n  Second:\n    Type: Number\n    Default: 10\n  Third:\n    Default: \"0\"\n"
	want := "Parameters:\n  First:\n    Type: Number\n    Default: \"0\"\n  Second:\n    Type: Number\n    Default: 10\n  Third:\n    Default: \"0\"\n"
	require.Equal(t, want, string(quoteZeroDefaults([]byte(in))))
}
