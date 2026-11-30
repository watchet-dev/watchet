//go:build alerttest

package main

import (
	"github.com/watchet-dev/watchet/internal/hub/alerting/alerttest"
	"github.com/watchet-dev/watchet/internal/hub/app"
)

func init() { app.AddModule(alerttest.New()) }
