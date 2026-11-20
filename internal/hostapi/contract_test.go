package hostapi_test

import (
	"testing"

	"github.com/cplieger/manade/internal/hostapi/hostapitest"
)

func TestTheClientKeepsTheHostAPIContract(t *testing.T) {
	hostapitest.Client(t)
}
