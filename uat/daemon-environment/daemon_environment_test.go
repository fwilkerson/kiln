// Package daemonenvironment holds the acceptance tests of spec 25, in .kiln/specs/daemon-environment.md. Its title is
// "The daemon runs a project as the developer's terminal does". TestAT<N> runs testdata/at<N>.txtar, the script of
// the spec's acceptance test N.
//
// A script's login shell is /bin/zsh, which reads the .zprofile of the script's HOME. A script appends to that file
// what the developer's profile does.
package daemonenvironment

import (
	"testing"

	"github.com/fwilkerson/kiln/internal/scenariotest"
)

func TestMain(m *testing.M) { scenariotest.Main(m) }

func TestAT1(t *testing.T) { scenariotest.Run(t, "testdata/at1.txtar") }

func TestAT2(t *testing.T) { scenariotest.Run(t, "testdata/at2.txtar") }

func TestAT3(t *testing.T) { scenariotest.Run(t, "testdata/at3.txtar") }
