//go:build integration

package stack

import (
	"os"
	"testing"

	"github.com/suryasuharna23/rupi/internal/storage/storagetest"
)

func TestMain(m *testing.M) { os.Exit(storagetest.Run(m)) }
