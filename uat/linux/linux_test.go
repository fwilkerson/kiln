// Package linux holds the acceptance tests of spec 21, in .kiln/specs/linux.md. Its title is "kiln on Linux".
// TestAT<N> runs testdata/at<N>.txtar, the script of the spec's acceptance test N.
//
// Tests 2 and 3 hold Linux's own behavior, so each script skips on any other system.
package linux

import (
	"testing"

	"github.com/fwilkerson/kiln/internal/scenariotest"
)

func TestMain(m *testing.M) { scenariotest.Main(m) }

func TestAT1(t *testing.T) { scenariotest.Run(t, "testdata/at1.txtar") }

func TestAT2(t *testing.T) { scenariotest.Run(t, "testdata/at2.txtar") }

func TestAT3(t *testing.T) { scenariotest.Run(t, "testdata/at3.txtar") }
