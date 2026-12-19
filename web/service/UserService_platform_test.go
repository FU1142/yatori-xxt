package service

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"yatori-go-console/entity/pojo"
	"yatori-go-console/global"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestAccountPlatformBoundary(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "users.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB.Close() })
	previousDB := global.GlobalDB
	global.GlobalDB = db
	t.Cleanup(func() { global.GlobalDB = previousDB })
	if err := db.AutoMigrate(&pojo.UserPO{}); err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	router.POST("/add", AddUserService)
	router.POST("/update", UpdateUserService)
	router.POST("/check", AccountLoginCheckService)
	router.POST("/login", LoginUserService)
	router.GET("/list", UserListService)
	router.GET("/info/:uid", GetAccountInformService)
	router.GET("/courses/:uid", AccountCourseListService)
	router.GET("/start/:uid", StartBrushService)
	router.GET("/stop/:uid", StopBrushService)
	tests := []struct {
		name   string
		method string
		path   string
		body   string
		status int
	}{
		{"add removed", "POST", "/add", `{"accountType":"REMOVED","account":"old","password":"test"}`, 400},
		{"update removed", "POST", "/update", `{"uid":"test","accountType":"REMOVED"}`, 400},
		{"check removed", "POST", "/check", `{"accountType":"REMOVED"}`, 400},
		{"login removed", "POST", "/login", `{"accountType":"REMOVED"}`, 400},
		{"add learning", "POST", "/add", `{"accountType":"XUEXITONG","account":"test","password":"test"}`, 200},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			req := httptest.NewRequest(test.method, test.path, strings.NewReader(test.body))
			req.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, req)
			if response.Code != test.status {
				t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
			}
			if test.name == "add learning" {
				var body struct {
					Code int            `json:"code"`
					Data map[string]any `json:"data"`
				}
				if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
					t.Fatal(err)
				}
				if body.Code != 200 || body.Data["accountType"] != "XUEXITONG" {
					t.Fatalf("body = %s", response.Body.String())
				}
				if _, exists := body.Data["url"]; exists {
					t.Fatal("响应包含已删除的平台 URL 字段")
				}
			}
		})
	}
	old := pojo.UserPO{Uid: "legacy", AccountType: "REMOVED", Account: "old", Password: "test", UserConfigJson: `{}`}
	if err := db.Create(&old).Error; err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/list", nil))
	var listed struct {
		Data struct {
			Users []pojo.UserPO `json:"users"`
			Total int64         `json:"total"`
		} `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if listed.Data.Total != 1 || len(listed.Data.Users) != 1 || listed.Data.Users[0].AccountType != "XUEXITONG" {
		t.Fatalf("账号列表包含其他平台: %s", response.Body.String())
	}
	for _, path := range []string{"/info/legacy", "/courses/legacy", "/start/legacy", "/stop/legacy"} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != http.StatusBadRequest {
			t.Fatalf("%s status = %d", path, response.Code)
		}
	}
	for _, request := range []struct {
		path string
		body string
	}{
		{"/check", `{"uid":"legacy"}`},
		{"/login", `{"uid":"legacy"}`},
	} {
		response := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, request.path, strings.NewReader(request.body))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(response, req)
		if response.Code != http.StatusBadRequest {
			t.Fatalf("%s status = %d", request.path, response.Code)
		}
	}
}
