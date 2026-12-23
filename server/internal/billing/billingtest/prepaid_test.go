package billingtest_test

import (
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/billing/billingtest"
)

func TestPrepaid(t *testing.T) {
	billingtest.Run(t, func(*testing.T) billingtest.World { return billingtest.NewPrepaid() })
}
