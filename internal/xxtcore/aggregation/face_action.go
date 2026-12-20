package aggregation

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/thedevsaddam/gojsonq"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/utils"
)

func VerifyFaceContext(ctx context.Context, cache *api.Session, courseId, classId, cpi, chapterId string) (string, error) {
	profile, err := cache.FetchFaceProfileContext(ctx, "")
	if err != nil {
		return "", err
	}
	body, err := cache.VerifyFaceArchiveContext(ctx, classId, courseId, chapterId, cpi, profile.ObjectID)
	if err != nil {
		return "", err
	}
	if err := validateFaceSubmission(body); err != nil {
		return "", err
	}
	return profile.ObjectID, nil
}

func validateFaceSubmission(body string) error {
	var response struct {
		Status   *bool        `json:"status"`
		Code     *json.Number `json:"code"`
		Msg      string       `json:"msg"`
		DataJSON *struct {
			IsSync        *json.Number `json:"isSync"`
			CompareResult *json.Number `json:"compareResult"`
		} `json:"dataJson"`
	}
	if err := json.Unmarshal([]byte(body), &response); err != nil {
		return fmt.Errorf("解析档案人脸校验响应失败: %w; 响应: %s", err, body)
	}
	if (response.Status != nil && !*response.Status) || (response.Code != nil && response.Code.String() != "0") {
		return fmt.Errorf("档案人脸校验未通过; 响应: %s", body)
	}
	if response.DataJSON != nil {
		data := response.DataJSON
		if (data.IsSync == nil || data.IsSync.String() != "0") && (data.CompareResult == nil || data.CompareResult.String() != "0") {
			return fmt.Errorf("档案人脸比对未通过; 响应: %s", body)
		}
	}
	if response.Msg != "" && response.Msg != "通过" && response.Msg != "识别通过" {
		return fmt.Errorf("档案人脸校验未通过; 响应: %s", body)
	}
	if response.Status == nil && response.Code == nil && response.Msg == "" {
		return fmt.Errorf("档案人脸校验缺少明确通过状态; 响应: %s", body)
	}
	return nil
}

func SubmitFaceVerificationContext(ctx context.Context, cache *api.Session, courseId, classId, cpi, chapterId, enc, videojobid, chaptervideoobjectid, mid, videoRandomCollectTime string) (string, string, string, string, error) {
	profile, err := cache.FetchFaceProfileContext(ctx, "")
	if err != nil {
		return "", "", "", "", err
	}
	uuid, qrEnc, err := cache.FetchFaceChallengeContext(ctx, courseId, classId, chapterId, cpi, enc, videojobid, chaptervideoobjectid)
	if err != nil {
		return "", "", "", "", err
	}
	body, err := cache.VerifyFaceChallengeContext(ctx, classId, courseId, uuid, qrEnc, cpi, profile.ObjectID)
	if err != nil {
		return "", "", "", "", err
	}
	if err := validateFaceSubmission(body); err != nil {
		return "", "", "", "", err
	}
	state, err := cache.FetchFaceChallengeStateContext(ctx, uuid, qrEnc, classId, courseId, cpi, mid, videojobid, videoRandomCollectTime, chapterId)
	if err != nil {
		return "", "", "", "", err
	}
	successEnc, err := parseFaceCaptureState(state)
	if err != nil {
		return "", "", "", "", err
	}
	return uuid, qrEnc, profile.ObjectID, successEnc, nil
}

func parseFaceCaptureState(body string) (string, error) {
	var response struct {
		Code          *json.Number `json:"code"`
		Status        *json.Number `json:"status"`
		CompareResult *json.Number `json:"compareResult"`
		SuccessEnc    string       `json:"videoFaceCaptureSuccessEnc"`
	}
	if err := json.Unmarshal([]byte(body), &response); err != nil {
		return "", fmt.Errorf("解析人脸校验状态失败: %w; 响应: %s", err, body)
	}
	if response.Code == nil || response.Code.String() != "0" || response.Status == nil || response.Status.String() != "2" || response.CompareResult == nil || response.CompareResult.String() != "0" || strings.TrimSpace(response.SuccessEnc) == "" {
		return "", fmt.Errorf("人脸校验尚未确认通过; 响应: %s", body)
	}
	return response.SuccessEnc, nil
}

func Reauthenticate(ctx context.Context, cache *api.Session) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	utils.Print(utils.DEBUG, "触发验证码或者202，正在绕过...")
	cache.SetCookies([]*http.Cookie{})
	loginResult, err := cache.LoginContext(ctx, 5)
	if err != nil {
		return err
	}
	if gojsonq.New().JSONString(loginResult).Find("status") == nil {
		if gojsonq.New().JSONString(loginResult).Find("msg2") != nil {
			utils.Print(utils.INFO, gojsonq.New().JSONString(loginResult).Find("msg2").(string))
		} else {
			utils.Print(utils.INFO, loginResult)
		}
	}
	if _, err := cache.FetchCourseListContext(ctx, 5, nil); err != nil {
		return err
	}
	utils.Print(utils.DEBUG, "重新登录后cookie值>>", fmt.Sprintf("%+v", cache.GetCookies()))
	return nil
}
