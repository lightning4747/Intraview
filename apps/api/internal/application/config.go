package application

import "time"

type KillSwitches struct {
	DisableSignups    bool
	DisableInterviews bool
	DisableLLMJobs    bool
}

type DailyCaps struct {
	Signups    int
	Roasts     int
	Improves   int
	Interviews int
}

type Config struct {
	KillSwitches          KillSwitches
	DailyCaps             DailyCaps
	SessionTTL            time.Duration
	SessionTouchThreshold time.Duration
	ResumeRetention       time.Duration
	InterviewWatchdog     time.Duration
	InterviewReaper       time.Duration
	MaxResumeBytes        int64
}

func DefaultConfig() Config {
	return Config{
		DailyCaps: DailyCaps{
			Signups:    50,
			Roasts:     100,
			Improves:   100,
			Interviews: 30,
		},
		SessionTTL:            7 * 24 * time.Hour,
		SessionTouchThreshold: time.Hour,
		ResumeRetention:       7 * 24 * time.Hour,
		InterviewWatchdog:     90 * time.Second,
		InterviewReaper:       12 * time.Minute,
		MaxResumeBytes:        5 << 20, // 5 MiB
	}
}
