// Package appserver holds the acceptance tests of spec 19, "A session runs the app it builds", in
// .kiln/specs/app-server.md. TestAT<N> runs testdata/at<N>.txtar, the script of the spec's acceptance test N.
//
// A scripted session's command reads KILN_PORT, which holds the first of the 10 ports kiln gives the session.
package appserver

import (
	"testing"

	"github.com/fwilkerson/kiln/internal/scenariotest"
)

func TestMain(m *testing.M) { scenariotest.Main(m) }

func TestAT1(t *testing.T) { scenariotest.Run(t, "testdata/at1.txtar") }

func TestAT2(t *testing.T) { scenariotest.Run(t, "testdata/at2.txtar") }

func TestAT3(t *testing.T) { scenariotest.Run(t, "testdata/at3.txtar") }
