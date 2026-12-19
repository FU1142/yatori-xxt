package web

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"time"
	"yatori-go-console/config"
	"yatori-go-console/utils"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// 拉取账号列表
func UserListService(c *gin.Context) {
	users, total, err := QueryUsers(GlobalDB, 1, 10)
	if err != nil {
		c.JSON(http.StatusOK, Response{
			Code:    400,
			Message: err.Error(),
		})
		return
	}
	//转换列表--------------
	resUserList := []map[string]any{}
	for _, user := range users {
		toMap := utils.StructToMap(user)
		userActivity := GetUserActivity(user)
		if userActivity != nil {
			if xxt, ok := (*userActivity).(*XXTActivity); ok {
				toMap["isRunning"] = xxt.IsRunning
			}
		} else {
			toMap["isRunning"] = false
		}

		resUserList = append(resUserList, toMap)
	}
	c.JSON(http.StatusOK, Response{
		Code:    200,
		Message: "拉取账号成功",
		Data: gin.H{
			"users": resUserList,
			"total": total,
		},
	})
}

// 添加账号
func AddUserService(c *gin.Context) {
	// 1. 定义结构体用于接收 JSON
	var req AddAccountRequest
	// 2. 解析 JSON 到结构体
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{
			"code": 400,
			"msg":  "请求参数错误: " + err.Error(),
		})
		return
	}
	if err := config.ValidateAccountType(req.AccountType); err != nil {
		c.JSON(http.StatusBadRequest, Response{Code: 400, Message: err.Error()})
		return
	}
	//检测账号是否已存在
	userPo := UserPO{
		AccountType: req.AccountType,
		Account:     req.Account,
	}
	user, _ := QueryUser(GlobalDB, userPo)
	if user != nil {
		c.JSON(http.StatusOK, gin.H{
			"code": 400,
			"msg":  "该账号已存在",
		})
		return
	}

	uuidV7, _ := uuid.NewV7()
	userPo.Uid = uuidV7.String()   //设置uuid值
	userPo.Password = req.Password //设置密码
	userConfig := config.User{
		AccountType: userPo.AccountType,
		Account:     userPo.Account,
		Password:    userPo.Password,
	}

	userConfigJson, err2 := json.Marshal(userConfig)
	if err2 != nil {
		c.JSON(http.StatusOK, Response{
			Code:    400,
			Message: err2.Error(),
		})
		return
	}
	userPo.UserConfigJson = string(userConfigJson) //赋值Config配置

	err := InsertUser(GlobalDB, &userPo)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"code": 400,
			"msg":  err.Error(),
		})
		return
	}
	//登录成功
	c.JSON(200,
		Response{
			Code:    200,
			Message: "添加账号成功",
			Data:    &userPo,
		})
}

// 删除账号
func DeleteUserService(c *gin.Context) {
	var req DeleteAccountRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, Response{
			Code:    400,
			Message: "数据转换失败",
		})
		return
	}
	//如果uid不为空则采用uid方式删除
	if req.Uid != "" {
		err := DeleteUser(GlobalDB, &UserPO{Uid: req.Uid})
		if err != nil {
			c.JSON(http.StatusOK, Response{
				Code:    400,
				Message: "删除失败",
			})
			return
		}
	} else if req.AccountType != "" && req.Account != "" { //如果uid方式没有，则直接使用账号和账号类型方式联合查询删除
		err := DeleteUser(GlobalDB, &UserPO{
			AccountType: req.AccountType,
			Account:     req.Account,
		})
		if err != nil {
			c.JSON(http.StatusOK, Response{
				Code:    400,
				Message: "删除失败",
			})
			return
		}
	}

	c.JSON(200,
		Response{
			Code:    200,
			Message: "删除成功",
		})
}

// 检查账号密码是否正确
func AccountLoginCheckService(c *gin.Context) {
	// 1. 定义结构体用于接收 JSON
	var req AccountLoginCheckRequest
	// 2. 解析 JSON 到结构体
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK,
			Response{
				Code:    400,
				Message: "请求参数错误: " + err.Error(),
			})
		return
	}
	if req.AccountType != "" {
		if err := config.ValidateAccountType(req.AccountType); err != nil {
			c.JSON(http.StatusBadRequest, Response{Code: 400, Message: err.Error()})
			return
		}
	}
	//如果是uid检测登录则先查询
	if req.Uid != "" {
		user, _ := QueryUser(GlobalDB, UserPO{Uid: req.Uid})
		if user == nil {
			c.JSON(http.StatusOK,
				Response{
					Code:    400,
					Message: "该账号不存在",
				})
			return
		}
		if err := config.ValidateAccountType(user.AccountType); err != nil {
			c.JSON(http.StatusBadRequest, Response{Code: 400, Message: err.Error()})
			return
		}
	}

	c.JSON(http.StatusOK, Response{
		Code:    200,
		Message: "账号登录正常",
	})
}

// 获取账号配置信息
func GetAccountInformService(c *gin.Context) {
	uid := c.Param("uid")
	//检测账号是否已存在
	user, _ := QueryUser(GlobalDB, UserPO{
		Uid: uid,
	})
	if user == nil {
		c.JSON(http.StatusOK, gin.H{
			"code": 400,
			"msg":  "该账号不存在",
		})
		return
	}
	if err := config.ValidateAccountType(user.AccountType); err != nil {
		c.JSON(http.StatusBadRequest, Response{Code: 400, Message: err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"code": 200,
		"msg":  "拉取信息成功",
		"data": gin.H{
			"user": user,
		},
	})
}

// 登录账号
func LoginUserService(c *gin.Context) {
	// 1. 定义结构体用于接收 JSON
	var req UserPO
	// 2. 解析 JSON 到结构体
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{
			"code": 400,
			"msg":  "请求参数错误: " + err.Error(),
		})
		return
	}
	if req.AccountType != "" {
		if err := config.ValidateAccountType(req.AccountType); err != nil {
			c.JSON(http.StatusBadRequest, Response{Code: 400, Message: err.Error()})
			return
		}
	}
	if req.Uid != "" {
		user, err := QueryUser(GlobalDB, UserPO{Uid: req.Uid})
		if err != nil {
			c.JSON(http.StatusBadRequest, Response{Code: 400, Message: err.Error()})
			return
		}
		if err := config.ValidateAccountType(user.AccountType); err != nil {
			c.JSON(http.StatusBadRequest, Response{Code: 400, Message: err.Error()})
			return
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"code": 200,
		"msg":  "登录成功",
	})
}

// 更新账号信息
func UpdateUserService(c *gin.Context) {
	var req UserPO

	// 绑定 JSON
	if err := c.ShouldBindJSON(&req); err != nil {
		data, _ := c.GetRawData()
		fmt.Println(string(data))
		c.JSON(http.StatusOK, Response{
			Code:    400,
			Message: "JSON 解析失败",
		})
		return
	}

	// Uid 必须存在
	if req.Uid == "" {
		c.JSON(http.StatusOK, Response{
			Code:    400,
			Message: "UID 不能为空",
		})
		return
	}

	// 将结构体转为 map 并过滤空字段
	updateMap := make(map[string]interface{})

	// 手动挑选可修改字段（最安全方式）
	if req.AccountType != "" {
		if err := config.ValidateAccountType(req.AccountType); err != nil {
			c.JSON(http.StatusBadRequest, Response{Code: 400, Message: err.Error()})
			return
		}
		updateMap["account_type"] = req.AccountType
	}
	if req.Account != "" {
		updateMap["account"] = req.Account
	}
	if req.Password != "" {
		updateMap["password"] = req.Password
	}

	// 空字段检查
	if len(updateMap) == 0 {
		c.JSON(200, Response{
			Code:    400,
			Message: "没有可更新的字段",
		})
		return
	}

	// 调用 DAO 更新
	if err := UpdateUser(GlobalDB, req.Uid, updateMap); err != nil {
		c.JSON(http.StatusOK, Response{
			Code:    500,
			Message: err.Error(),
		})
		return
	}

	c.JSON(200, gin.H{
		"code": 200,
		"msg":  "更新成功",
	})
}

// 拉取课程列表
func AccountCourseListService(c *gin.Context) {
	// 2. 解析 JSON 到结构体
	uid := c.Param("uid")
	//检测账号是否已存在
	user, _ := QueryUser(GlobalDB, UserPO{
		Uid: uid,
	})
	if user == nil {
		c.JSON(http.StatusOK, Response{
			Code:    400,
			Message: "该账号不存在",
		})
		return
	}

	if err := config.ValidateAccountType(user.AccountType); err != nil {
		c.JSON(http.StatusBadRequest, Response{Code: 400, Message: err.Error()})
		return
	}
	userActivity := GetUserActivity(*user)
	//如果没有活动中的账号则添加活动账号
	if userActivity == nil {
		//构建用户活动
		createActivity, err := BuildUserActivity(*user)
		if err != nil {
			c.JSON(http.StatusBadRequest, Response{Code: 400, Message: err.Error()})
			return
		}
		userActivity = &createActivity
		PutUserActivity(*user, &createActivity)
	}
	//如果是学习通
	if xxt, ok1 := (*userActivity).(XXTAbility); ok1 {
		list, err := xxt.PullCourseList()
		if err != nil {
			fmt.Println(err)
		}
		//转换为标准类型的列表数据
		courseList := []CourseInformResponse{}
		for _, course := range list {
			courseList = append(courseList, CourseInformResponse{
				CourseId:   course.CourseID,
				CourseName: course.CourseName,
				Progress:   float32(course.JobRate),
				Instructor: course.CourseTeacher,
			})
		}
		//fmt.Println(list)
		c.JSON(http.StatusOK, Response{
			Code:    200,
			Message: "拉取信息成功",
			Data:    gin.H{"courseList": courseList},
		})
	}

}

// 开始刷课
func StartBrushService(c *gin.Context) {
	uid := c.Param("uid")
	user, err := QueryUser(GlobalDB, UserPO{
		Uid: uid,
	})
	if err != nil {
		c.JSON(http.StatusOK, Response{
			Code:    400,
			Message: err.Error(),
		})
		return
	}
	if err := config.ValidateAccountType(user.AccountType); err != nil {
		c.JSON(http.StatusBadRequest, Response{Code: 400, Message: err.Error()})
		return
	}
	userActivity := GetUserActivity(*user)
	if userActivity == nil {
		c.JSON(http.StatusBadRequest, Response{Code: 400, Message: "请先拉取课程并登录账号"})
		return
	}
	go func() {
		// 调用Start方法
		(*userActivity).Start()
	}()

	c.JSON(200, gin.H{
		"code": 200,
		"msg":  "启动成功",
	})
}

// 停止任务
func StopBrushService(c *gin.Context) {
	uid := c.Param("uid")
	user, err := QueryUser(GlobalDB, UserPO{
		Uid: uid,
	})
	if err != nil {
		c.JSON(400, gin.H{})
		return
	}
	if user == nil {
		c.JSON(400, gin.H{})
		return
	}
	if err := config.ValidateAccountType(user.AccountType); err != nil {
		c.JSON(http.StatusBadRequest, Response{Code: 400, Message: err.Error()})
		return
	}
	userActivity := GetUserActivity(*user)
	if userActivity == nil {
		c.JSON(400, gin.H{})
		return
	}
	// 根据账号类型断言为具体活动类型并设置IsRunning
	if xxt, ok := (*userActivity).(*XXTActivity); ok {
		xxt.IsRunning = false
	}
	(*userActivity).Stop()
	//userActivity.Kill()
	c.JSON(http.StatusOK, Response{
		Code:    200,
		Message: "停止成功",
	})
}

// StreamLog 日志同步接口（SSE）
func StreamLog(c *gin.Context) {
	logID := c.Param("id")

	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("Connection", "keep-alive")

	file, err := os.Open(fmt.Sprintf(`./assets/logs/%s.log`, logID))
	if err != nil {
		c.String(500, "error open log file")
		return
	}
	defer file.Close()

	reader := bufio.NewReader(file)
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			time.Sleep(500 * time.Millisecond)
			continue
		}
		c.Writer.Write([]byte("data: " + line + "\n\n"))
		c.Writer.Flush()
	}
}
