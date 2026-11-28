package cli

import (
	"errors"

	"github.com/armcade-dev/armcade/internal/errs"
)

// asError maps any error to the contract: coded errors pass through, anything else is a bug ("internal").
func asError(err error, usage bool) *errs.Error {
	if coded, ok := errors.AsType[*errs.Error](err); ok {
		return coded
	}
	if usage {
		return errs.UsageOf(err.Error())
	}
	return errs.New(errs.Internal, nil, err.Error())
}
