package configcmd

import (
	"os"
	"testing"

	"github.com/sergiught/openfga-cli/internal/configtest"
)

func TestMain(m *testing.M) { os.Exit(configtest.Main(m)) }
