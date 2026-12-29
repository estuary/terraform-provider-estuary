package errors

import (
	"errors"
	"testing"

	"github.com/estuary/terraform-provider-estuary/internal/catalog"
)

func TestMarkPublicationConflict(test *testing.T) {
	expectations := map[string]struct {
		err      error
		conflict bool
	}{
		"expected publication ID not matched": {errors.New("stderr: expected publication ID 0000000000000000 was not matched (it's actually 117efc2f6100029f)"), true},
		"build failure":                       {errors.New("stderr: failed with status: buildFailed"), false},
	}

	for name, expected := range expectations {
		var got error = MarkPublicationConflict(expected.err)

		if errors.Is(got, catalog.ErrPublicationConflict) != expected.conflict || got.Error() != expected.err.Error() || !errors.Is(got, expected.err) {
			test.Errorf("%s: MarkPublicationConflict = %v, want the same error, conflict %v", name, got, expected.conflict)
		}
	}

	if MarkPublicationConflict(nil) != nil {
		test.Error("MarkPublicationConflict(nil) != nil")
	}
}
