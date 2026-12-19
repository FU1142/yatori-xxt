package activity

import (
	"testing"
	"yatori-go-console/entity/pojo"
)

func TestBuildUserActivity(t *testing.T) {
	tests := []struct {
		name        string
		accountType string
		configJSON  string
		wantError   bool
	}{
		{"learning", "XUEXITONG", `{"accountType":"XUEXITONG","account":"test"}`, false},
		{"removed platform", "REMOVED", `{}`, true},
		{"invalid config", "XUEXITONG", `{`, true},
		{"mismatched config", "XUEXITONG", `{"accountType":"REMOVED"}`, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			built, err := BuildUserActivity(pojo.UserPO{AccountType: test.accountType, UserConfigJson: test.configJSON})
			if (err != nil) != test.wantError {
				t.Fatalf("BuildUserActivity() error = %v", err)
			}
			if test.wantError {
				if built != nil {
					t.Fatal("无效配置创建了活动")
				}
				return
			}
			xxt, ok := built.(*XXTActivity)
			if !ok || xxt.User.Account != "test" || xxt.IsRunning {
				t.Fatalf("学习通活动初始化错误: %#v", built)
			}
		})
	}
}
