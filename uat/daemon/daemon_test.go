// Package daemon holds the acceptance tests of spec 20, "kiln schedules its own monitors", in .kiln/specs/daemon.md.
// TestAT<N> runs testdata/at<N>.txtar, the script of the spec's acceptance test N.
//
// A script runs kiln monitor daemon through _given/daemon, a shell script. It writes what the daemon prints to the
// file it is given. kill -INT stops the daemon with SIGTERM, and _given/daemon then exits 0. A daemon that ends by
// itself makes _given/daemon say so, and exit 1.
//
// A script sets $KILN_NOW, so its daemon looks once, at its start. A look runs one monitor at a time, by name. So a
// script awaits the line of the look's last monitor, or the line that says the daemon ended.
package daemon

import (
	"testing"

	"github.com/fwilkerson/kiln/internal/scenariotest"
)

func TestMain(m *testing.M) { scenariotest.Main(m) }

func TestAT1(t *testing.T) { scenariotest.Run(t, "testdata/at1.txtar") }

func TestAT2(t *testing.T) { scenariotest.Run(t, "testdata/at2.txtar") }

func TestAT3(t *testing.T) { scenariotest.Run(t, "testdata/at3.txtar") }

func TestAT4(t *testing.T) { scenariotest.Run(t, "testdata/at4.txtar") }

func TestAT5(t *testing.T) { scenariotest.Run(t, "testdata/at5.txtar") }

func TestAT6(t *testing.T) { scenariotest.Run(t, "testdata/at6.txtar") }

func TestAT7(t *testing.T) { scenariotest.Run(t, "testdata/at7.txtar") }

func TestAT8(t *testing.T) { scenariotest.Run(t, "testdata/at8.txtar") }

func TestAT9(t *testing.T) { scenariotest.Run(t, "testdata/at9.txtar") }

func TestAT10(t *testing.T) { scenariotest.Run(t, "testdata/at10.txtar") }

func TestAT11(t *testing.T) { scenariotest.Run(t, "testdata/at11.txtar") }

func TestAT12(t *testing.T) { scenariotest.Run(t, "testdata/at12.txtar") }
