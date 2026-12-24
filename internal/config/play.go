package config

import (
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"strings"
	"time"
)

const maximumAllowedOrigins = 32

// PlayConfig limits what browsers may do. Every value is a setting.
type PlayConfig struct {
	// AllowedOrigins are the pages that may connect, such as
	// "https://play.example.org". Without any, pages of this computer at the
	// server's own port may.
	AllowedOrigins         []string      `json:"allowed_origins"`
	MaxConnections         int           `json:"max_connections"`
	MaxPerAddress          int           `json:"max_connections_per_address"`
	MaxWaitingPerAddress   int           `json:"max_waiting_per_address"`
	FailedLoginsPerName    int           `json:"failed_logins_per_name"`
	FailedLoginsPerAddress int           `json:"failed_logins_per_address"`
	MaxMessageBytes        int           `json:"max_message_bytes"`
	MessagesPerSecond      int           `json:"messages_per_second"`
	MessageBurst           int           `json:"message_burst"`
	StepsPerSecond         int           `json:"steps_per_second"`
	StepBurst              int           `json:"step_burst"`
	LoginTimeout           time.Duration `json:"login_timeout"`
	SilenceTimeout         time.Duration `json:"silence_timeout"`
	AliveInterval          time.Duration `json:"alive_interval"`
	WriteTimeout           time.Duration `json:"write_timeout"`
	ResumeWindow           time.Duration `json:"resume_window"`
	PieceRequests          int           `json:"piece_requests"`
	PieceRequestsPerSecond int           `json:"piece_requests_per_second"`
}

// MarshalJSON writes times as people write them.
func (play PlayConfig) MarshalJSON() ([]byte, error) {
	type numbers PlayConfig
	return json.Marshal(struct {
		numbers
		LoginTimeout   string `json:"login_timeout"`
		SilenceTimeout string `json:"silence_timeout"`
		AliveInterval  string `json:"alive_interval"`
		WriteTimeout   string `json:"write_timeout"`
		ResumeWindow   string `json:"resume_window"`
	}{
		numbers(play), play.LoginTimeout.String(), play.SilenceTimeout.String(),
		play.AliveInterval.String(), play.WriteTimeout.String(), play.ResumeWindow.String(),
	})
}

func defaultPlay() PlayConfig {
	return PlayConfig{
		MaxConnections: 1_000, MaxPerAddress: 20, MaxWaitingPerAddress: 5,
		FailedLoginsPerName: 5, FailedLoginsPerAddress: 20,
		MaxMessageBytes: 4 << 10, MessagesPerSecond: 20, MessageBurst: 40, StepsPerSecond: 40, StepBurst: 80,
		LoginTimeout: 30 * time.Second, SilenceTimeout: 15 * time.Second, AliveInterval: 5 * time.Second,
		WriteTimeout: 10 * time.Second, ResumeWindow: 30 * time.Second,
		PieceRequests: 500, PieceRequestsPerSecond: 50,
	}
}

func (play PlayConfig) validate() error {
	for _, value := range []struct{ value, minimum, maximum int }{
		{play.MaxConnections, 1, 100_000},
		{play.MaxPerAddress, 1, play.MaxConnections},
		{play.MaxWaitingPerAddress, 1, play.MaxPerAddress},
		{play.FailedLoginsPerName, 1, 1_000},
		{play.FailedLoginsPerAddress, 1, 1_000},
		{play.MaxMessageBytes, 4 << 10, 64 << 10},
		{play.MessagesPerSecond, 1, 1_000},
		{play.MessageBurst, 1, 10_000},
		// Whoever walks sends 20 a second.
		{play.StepsPerSecond, 20, 1_000},
		{play.StepBurst, 20, 10_000},
		{play.PieceRequests, 1, 100_000},
		{play.PieceRequestsPerSecond, 1, 100_000},
	} {
		if value.value < value.minimum || value.value > value.maximum {
			return errors.New("a connection limit is outside supported bounds")
		}
	}
	// The browser is told these in whole seconds.
	for _, value := range []time.Duration{play.LoginTimeout, play.SilenceTimeout, play.ResumeWindow} {
		if value < time.Second || value > time.Hour || value%time.Second != 0 {
			return errors.New("a connection time is not in whole seconds from 1 s to 1 h")
		}
	}
	if play.AliveInterval <= 0 || play.AliveInterval > play.SilenceTimeout/2 {
		return errors.New("the alive interval must be at most half of the silence timeout")
	}
	if play.WriteTimeout <= 0 || play.WriteTimeout > time.Minute {
		return errors.New("the write timeout is outside supported bounds")
	}
	if len(play.AllowedOrigins) > maximumAllowedOrigins {
		return errors.New("there are too many allowed origins")
	}
	for _, origin := range play.AllowedOrigins {
		parsed, err := url.Parse(origin)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" ||
			origin != strings.ToLower(parsed.Scheme+"://"+parsed.Host) || strings.Contains(origin, "*") ||
			strings.HasSuffix(parsed.Host, ":") || parsed.Port() == map[string]string{"http": "80", "https": "443"}[parsed.Scheme] {
			return errors.New(`an allowed origin must look like "https://play.example.org", in lower case and without a path or the usual port`)
		}
	}
	return nil
}

// Origins returns the pages that may connect, as browsers write them.
func (configuration Config) Origins() []string {
	if len(configuration.Play.AllowedOrigins) > 0 {
		return configuration.Play.AllowedOrigins
	}
	_, port, _ := net.SplitHostPort(configuration.ListenAddress)
	if port == "80" { // Browsers leave out the usual port.
		return []string{"http://localhost", "http://127.0.0.1", "http://[::1]"}
	}
	return []string{"http://localhost:" + port, "http://127.0.0.1:" + port, "http://[::1]:" + port}
}

// isLoopback says whether only this computer can reach the address.
func isLoopback(host string) bool {
	address := net.ParseIP(host)
	return host == "localhost" || (address != nil && address.IsLoopback())
}
