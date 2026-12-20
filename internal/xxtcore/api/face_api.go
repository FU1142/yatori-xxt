package api

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/utils"
)

type FaceProfile struct {
	ObjectID string
	HTTP     string
}

func (cache *Session) FetchFaceProfileContext(ctx context.Context, puid string) (FaceProfile, error) {
	return cache.getHistoryFaceProfile(ctx, puid, cache.requestClient())
}

func (cache *Session) getHistoryFaceProfile(ctx context.Context, puid string, client *http.Client) (FaceProfile, error) {
	if puid == "" {
		for _, cookie := range cache.cookies {
			if cookie.Name == "UID" {
				puid = cookie.Value
				break
			}
		}
	}
	if strings.TrimSpace(puid) == "" {
		return FaceProfile{}, errors.New("档案人脸请求缺少用户 UID")
	}
	hash := md5.Sum([]byte(puid + "uWwjeEKsri"))
	target := "https://passport2-api.chaoxing.com/api/getUserFaceid?enc=" + hex.EncodeToString(hash[:])
	body, err := cache.faceRequestContext(ctx, client, http.MethodGet, target, nil)
	if err != nil {
		return FaceProfile{}, err
	}
	var response struct {
		Result *int `json:"result"`
		Data   struct {
			HTTP     string `json:"http"`
			ObjectID string `json:"objectid"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &response); err != nil {
		return FaceProfile{}, fmt.Errorf("解析档案人脸响应失败: %w; 响应: %s", err, body)
	}
	if response.Result == nil || *response.Result != 1 {
		return FaceProfile{}, fmt.Errorf("档案人脸接口未返回成功 result; 响应: %s", body)
	}
	profile := FaceProfile{ObjectID: strings.TrimSpace(response.Data.ObjectID), HTTP: strings.TrimSpace(response.Data.HTTP)}
	if profile.ObjectID == "" || profile.HTTP == "" {
		return FaceProfile{}, fmt.Errorf("档案人脸接口缺少 objectid 或照片地址; 响应: %s", body)
	}
	return profile, nil
}

func (cache *Session) faceRequestContext(ctx context.Context, client *http.Client, method, target string, form url.Values) (string, error) {
	var payload io.Reader
	if form != nil {
		payload = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, target, payload)
	if err != nil {
		return "", err
	}
	for _, cookie := range cache.cookies {
		req.AddCookie(cookie)
	}
	req.Header.Set("User-Agent", GetUA("mobile"))
	req.Header.Set("Accept", "*/*")
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	res, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return "", err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return "", fmt.Errorf("人脸接口 HTTP %d; 响应: %s", res.StatusCode, body)
	}
	utils.CookiesAddNoRepetition(&cache.cookies, res.Cookies())
	return string(body), nil
}

func (cache *Session) FetchFaceChallengeContext(ctx context.Context, courseId, clazzid, chapterId, cpi, enc, videojobid, chaptervideoobjectid string) (string, string, error) {
	query := url.Values{"chapterId": {chapterId}, "courseId": {courseId}, "clazzid": {clazzid}, "enc": {enc}}
	body, err := cache.faceRequestContext(ctx, cache.requestClient(), http.MethodGet, "https://mooc1.chaoxing.com/mooc-ans/mycourse/studentstudy?"+query.Encode(), nil)
	if err != nil {
		return "", "", err
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(body))
	if err != nil {
		return "", "", err
	}
	uuid, _ := doc.Find("input#uuid").First().Attr("value")
	qrEnc, _ := doc.Find("input#qrcEnc").First().Attr("value")
	if uuid == "" {
		uuid, _ = doc.Find("input#videouuid").First().Attr("value")
	}
	if qrEnc == "" {
		qrEnc, _ = doc.Find("input#videoqrcEnc").First().Attr("value")
	}
	if uuid == "" || qrEnc == "" {
		return "", "", fmt.Errorf("人脸校验页面缺少 uuid 或 qrcEnc; 响应: %s", body)
	}
	query = url.Values{"uuid": {uuid}, "enc": {qrEnc}, "clazzid": {clazzid}, "videojobid": {videojobid}, "chaptervideoobjectid": {chaptervideoobjectid}, "videoCollectTime": {"0"}}
	body, err = cache.faceRequestContext(ctx, cache.requestClient(), http.MethodGet, "https://mooc1.chaoxing.com/mooc-ans/qr/produce?"+query.Encode(), nil)
	if err != nil {
		return "", "", err
	}
	var response struct {
		Status  any    `json:"status"`
		NewEnc  string `json:"newEnc"`
		NewUUID string `json:"newUuid"`
	}
	if err := json.Unmarshal([]byte(body), &response); err != nil {
		return "", "", fmt.Errorf("解析人脸二维码响应失败: %w; 响应: %s", err, body)
	}
	statusOK := false
	switch value := response.Status.(type) {
	case bool:
		statusOK = value
	case string:
		statusOK = strings.EqualFold(value, "true") || value == "1"
	case float64:
		statusOK = int(value) == 1
	}
	if !statusOK || response.NewEnc == "" || response.NewUUID == "" {
		return "", "", fmt.Errorf("人脸二维码未生成; 响应: %s", body)
	}
	return response.NewUUID, response.NewEnc, nil
}

func (cache *Session) VerifyFaceArchiveContext(ctx context.Context, classId, courseId, knowledgeId, cpi, objectId string) (string, error) {
	form := url.Values{
		"courseId": {courseId}, "clazzId": {classId}, "cpi": {cpi}, "chapterId": {knowledgeId},
		"objectId": {objectId}, "liveDetectionStatus": {"1"}, "type": {"1"},
		"signt": {""}, "signk": {""}, "cxtime": {""}, "cxcid": {""},
	}
	query := url.Values{"courseId2": {courseId}}
	return cache.faceRequestContext(ctx, cache.requestClient(), http.MethodPost, "https://mooc1-api.chaoxing.com/mooc-ans/facephoto/clientfacecheckstatus?"+query.Encode(), form)
}

func (cache *Session) VerifyFaceChallengeContext(ctx context.Context, clazzId, courseId, uuid, qrcEnc, cpi, objectId string) (string, error) {
	query := url.Values{"uuid2": {uuid}, "clazzId2": {clazzId}}
	form := url.Values{
		"clazzId": {clazzId}, "courseId": {courseId}, "uuid": {uuid}, "qrcEnc": {qrcEnc}, "cpi": {cpi},
		"objectId": {objectId}, "liveDetectionStatus": {"0"}, "knowledgeid": {"0"}, "videoCollectTime": {"0"},
		"signt": {""}, "signk": {""}, "cxtime": {""}, "cxcid": {""}, "videojobid": {""}, "chaptervideoobjectid": {""},
	}
	return cache.faceRequestContext(ctx, cache.requestClient(), http.MethodPost, "https://mooc1-api.chaoxing.com/qr/updateqrstatus?"+query.Encode(), form)
}

func (cache *Session) FetchFaceChallengeStateContext(ctx context.Context, uuid, enc, clazzid, courseid, cpi, mid, videoObjectId, videoRandomCollectTime, chapterId string) (string, error) {
	query := url.Values{
		"uuid": {uuid}, "enc": {enc}, "clazzid": {clazzid}, "courseid": {courseid}, "cpi": {cpi},
		"collectionTime": {"0"}, "mid": {mid}, "videoObjectId": {videoObjectId},
		"videoRandomCollectTime": {videoRandomCollectTime}, "chapterId": {chapterId},
	}
	return cache.faceRequestContext(ctx, cache.requestClient(), http.MethodGet, "https://mooc1.chaoxing.com/mooc-ans/qr/getqrstatus?"+query.Encode(), nil)
}
