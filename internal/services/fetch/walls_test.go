package fetch_test

import (
	"os"
	"testing"

	"kontor/internal/drivers/plugin"
)

func TestMain(m *testing.M) {
	plugin.Confine()
	os.Exit(m.Run())
}
