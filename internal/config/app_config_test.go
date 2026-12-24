package config

import "testing"

func TestAppConfigValidation(t *testing.T) {
	cfg := DefaultAppConfig()
	if cfg.AnswerMode != AnswerBuiltin || cfg.WorkerCount != 3 || cfg.AIProtocol != ChatCompletions || cfg.Validate() != nil {
		t.Fatalf("defaults: %+v", cfg)
	}
	for _, n := range []int{-1, 0, MaxWorkerCount + 1} {
		cfg.WorkerCount = n
		if cfg.Validate() == nil {
			t.Errorf("allowed %d workers", n)
		}
	}
	cfg.WorkerCount = MaxWorkerCount
	for _, mode := range []string{"unknown", AnswerBank, AnswerCustom} {
		cfg.AnswerMode = mode
		if cfg.Validate() == nil {
			t.Errorf("accepted mode %q without configuration", mode)
		}
	}
	cfg.AnswerMode = AnswerBank
	for _, u := range []string{"http://localhost:5000/search", "https://bank.example.test", "http://[::1]:8080/api"} {
		cfg.QuestionBankURL = u
		if err := cfg.Validate(); err != nil {
			t.Errorf("%s: %v", u, err)
		}
	}
	for _, u := range []string{"file:///bank", "http://:9000", "https://localhost:65536", "https://foo bar", "http://first http://second", "http://first, http://second", "http://first,http://second"} {
		cfg.QuestionBankURL = u
		if cfg.Validate() == nil {
			t.Errorf("allowed %s", u)
		}
	}
	cfg.AnswerMode = AnswerCustom
	cfg.AIBaseURL = "http://localhost:11434"
	if cfg.Validate() == nil {
		t.Error("accepted missing model")
	}
	cfg.AIModel = "model"
	for _, proto := range []string{ChatCompletions, Responses} {
		cfg.AIProtocol = proto
		if err := cfg.Validate(); err != nil {
			t.Errorf("%s: %v", proto, err)
		}
	}
	cfg.AIProtocol = "auto"
	if cfg.Validate() == nil {
		t.Error("accepted auto")
	}
	cfg.AIProtocol = Responses
	cfg.AIBaseURL = "broken"
	if cfg.Validate() == nil {
		t.Error("accepted broken AI URL")
	}
	cfg.AnswerMode = AnswerBuiltin
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
}
