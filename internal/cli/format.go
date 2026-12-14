package cli

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/rodvieirasilva/phone-status/internal/config"
	"github.com/rodvieirasilva/phone-status/internal/output"
	"github.com/rodvieirasilva/phone-status/internal/stats"
	"github.com/rodvieirasilva/phone-status/internal/updates"
)

type updateView struct {
	AvailableText string        `json:"available_text"`
	CheckedAt     string        `json:"checked_at"`
	CheckedTS     int64         `json:"checked_ts"`
	Apps          []updates.App `json:"apps"`
	Available     bool          `json:"available"`
}

func makeUpdateView(apps []updates.App, at time.Time) updateView {
	available := updates.Available(apps)
	text := "up to date"
	if available {
		text = "updates available"
	}
	return updateView{
		AvailableText: text,
		CheckedAt:     at.Format("15:04"),
		CheckedTS:     at.Unix(),
		Apps:          apps,
		Available:     available,
	}
}

func (a *App) printSnapshot(s stats.Snapshot, out config.Output) {
	color := output.ColorEnabled(out.Color, a.IsTTY(), false)
	line := func(label, value string) {
		fmt.Fprintf(a.Stdout, "%-8s %s\n", label, value)
	}
	healthCode := "32"
	if s.Health.Level == 1 {
		healthCode = "33"
	} else if s.Health.Level >= 2 {
		healthCode = "31"
	}
	line("health", output.Paint(color, healthCode, s.Health.Text))
	line("battery", fmt.Sprintf("%d%% %s · %s °C · %s mA · %s V · %s",
		s.Battery.Percent, s.Battery.Status, s.Battery.Temp, s.Battery.Current, s.Battery.Voltage, s.Battery.Health))
	line("cpu", fmt.Sprintf("%d%% · %s °C · %d cores", s.CPU.Percent, s.CPU.Temp, s.CPU.Cores))
	line("load", fmt.Sprintf("%s (%d%% of %d)", s.Load.Raw, s.Load.Percent, s.Load.Cores))
	line("memory", fmt.Sprintf("%d%% of %d MB", s.Memory.UsedPercent, s.Memory.TotalMB))
	line("disk", fmt.Sprintf("%d%% used · %s GB free", s.Disk.UsedPercent, s.Disk.Free))
	line("wifi", fmt.Sprintf("%d dBm · quality %d", s.Net.WifiDBM, s.Net.WifiQuality))
	line("net", fmt.Sprintf("↓ %s MB  ↑ %s MB", s.Net.RX, s.Net.TX))
	line("uptime", s.Uptime.Human)
	if len(s.Services) > 0 {
		parts := make([]string, 0, len(s.Services))
		for _, svc := range s.Services {
			state := "down"
			if svc.Up {
				state = "up"
			}
			parts = append(parts, fmt.Sprintf("%s(%d) %s", svc.Name, svc.Port, state))
		}
		line("services", strings.Join(parts, " · "))
	}
	if v, ok := s.Updates.(updateView); ok {
		line("updates", fmt.Sprintf("%s · checked %s", v.AvailableText, v.CheckedAt))
		for _, app := range v.Apps {
			fmt.Fprintf(a.Stdout, "%-8s %s %s → %s\n", "", app.Name, orDash(app.Current), orDash(app.Latest))
		}
	}
}

func orDash(s string) string {
	if s == "" {
		return "?"
	}
	return s
}

func serviceRows(list []stats.Service) [][]string {
	rows := make([][]string, 0, len(list))
	for _, s := range list {
		state := "down"
		if s.Up {
			state = "up"
		}
		rows = append(rows, []string{s.Name, strconv.Itoa(s.Port), state})
	}
	return rows
}
