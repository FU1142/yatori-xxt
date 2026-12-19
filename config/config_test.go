package config

import (
	"os"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestValidateAccountType(t *testing.T) {
	for _, accountType := range []string{"XUEXITONG", "REMOVED", "", "xuexitong"} {
		t.Run(accountType, func(t *testing.T) {
			err := ValidateAccountType(accountType)
			if (err == nil) != (accountType == "XUEXITONG") {
				t.Fatalf("ValidateAccountType(%q) = %v", accountType, err)
			}
		})
	}
}

func TestSampleConfig(t *testing.T) {
	data, err := os.ReadFile("../command/config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var sample JSONDataForConfig
	if err := yaml.Unmarshal(data, &sample); err != nil {
		t.Fatal(err)
	}
	if len(sample.Users) != 1 {
		t.Fatalf("sample users = %d", len(sample.Users))
	}
	if err := ValidateAccountType(sample.Users[0].AccountType); err != nil {
		t.Fatal(err)
	}
	defaultValue(&sample)
	if *sample.Users[0].CoursesCustom.CxNode != 3 || *sample.Users[0].CoursesCustom.CxWorkSw != 1 {
		t.Fatal("学习通默认配置错误")
	}
}
