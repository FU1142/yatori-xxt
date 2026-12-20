package api

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/utils"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png"
	"io"
	"math/rand"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

type ExamFaceResult struct {
	FaceKey         string
	DetectionResult string
}

func (cache *Session) examFaceImages(ctx context.Context) ([]byte, []byte, error) {
	puid := cache.SessionPUID()
	if puid == "" {
		return nil, nil, errors.New("考试人脸缺少用户 puid")
	}
	paths, err := filepath.Glob(filepath.Join("faces", puid+"*.jpg"))
	if err != nil {
		return nil, nil, err
	}
	if len(paths) > 0 {
		first, err := os.ReadFile(paths[rand.Intn(len(paths))])
		if err != nil {
			return nil, nil, err
		}
		second, err := os.ReadFile(paths[rand.Intn(len(paths))])
		return first, second, err
	}
	enc := md5.Sum([]byte(puid + "uWwjeEKsri"))
	unsigned := "enc=" + hex.EncodeToString(enc[:]) + "&token=4faa8662c59590c6f43ae9fe5b002b42&_time=" + getTs()
	sign := md5.Sum([]byte(unsigned + "&DESKey=Z(AfY@XS"))
	body, err := cache.cxKittyFaceRequest(ctx, http.MethodGet, "https://passport2-api.chaoxing.com/api/getUserFaceid?"+unsigned+"&inf_enc="+hex.EncodeToString(sign[:]), nil, "")
	if err != nil {
		return nil, nil, err
	}
	var result struct {
		Result int `json:"result"`
		Data   struct {
			HTTP string `json:"http"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, nil, err
	}
	if result.Result != 1 || result.Data.HTTP == "" {
		return nil, nil, errors.New("未找到待上传人脸照片")
	}
	photo, err := cache.cxKittyFaceRequest(ctx, http.MethodGet, result.Data.HTTP, nil, "")
	return photo, photo, err
}

func (cache *Session) cxKittyFaceRequest(ctx context.Context, method, target string, payload io.Reader, contentType string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, target, payload)
	if err != nil {
		return nil, err
	}
	setCxKittyHeaders(req)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for _, cookie := range cache.cookies {
		req.AddCookie(cookie)
	}
	res, err := cache.requestClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}
	utils.CookiesAddNoRepetition(&cache.cookies, res.Cookies())
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, fmt.Errorf("考试人脸接口 HTTP %d: %s", res.StatusCode, body)
	}
	return body, nil
}

func (cache *Session) uploadExamFace(ctx context.Context, token string, photo []byte) (string, error) {
	decoded, _, err := image.Decode(bytes.NewReader(photo))
	if err != nil {
		return "", fmt.Errorf("读取考试人脸照片失败: %w", err)
	}
	bounds := decoded.Bounds()
	if bounds.Dx() < 2 || bounds.Dy() < 2 {
		return "", errors.New("考试人脸照片尺寸不足")
	}
	img := image.NewNRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	draw.Draw(img, img.Bounds(), decoded, bounds.Min, draw.Src)
	for n := rand.Intn(5); n > 0; n-- {
		x, y := rand.Intn(bounds.Dx()-1), rand.Intn(bounds.Dy()-1)
		pixel := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
		delta := rand.Intn(4) - 2
		if rand.Intn(2) == 0 {
			pixel.B = uint8(int(pixel.B) + delta)
		} else {
			pixel.G = uint8(int(pixel.G) + delta)
		}
		img.SetNRGBA(x, y, pixel)
	}
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, img, &jpeg.Options{Quality: 95}); err != nil {
		return "", err
	}
	var payload bytes.Buffer
	writer := multipart.NewWriter(&payload)
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", `form-data; name="file"; filename="`+getTs()+`.jpg"`)
	header.Set("Content-Type", "image/jpeg")
	part, err := writer.CreatePart(header)
	if err != nil {
		return "", err
	}
	if _, err = part.Write(encoded.Bytes()); err != nil {
		return "", err
	}
	if err = writer.Close(); err != nil {
		return "", err
	}
	query := url.Values{"uploadtype": {"face"}, "_token": {token}, "puid": {cache.SessionPUID()}}
	body, err := cache.cxKittyFaceRequest(ctx, http.MethodPost, "https://pan-yz.chaoxing.com/upload?"+query.Encode(), &payload, writer.FormDataContentType())
	if err != nil {
		return "", err
	}
	var result struct {
		Result   bool   `json:"result"`
		ObjectID string `json:"objectId"`
	}
	if err = json.Unmarshal(body, &result); err != nil {
		return "", err
	}
	if !result.Result || result.ObjectID == "" {
		return "", fmt.Errorf("考试人脸上传失败: %s", body)
	}
	return result.ObjectID, nil
}

func (cache *Session) SubmitExamFaceContext(ctx context.Context, examID, courseID, classID, cpi string) (ExamFaceResult, error) {
	photo, photo2, err := cache.examFaceImages(ctx)
	if err != nil {
		return ExamFaceResult{}, err
	}
	body, err := cache.cxKittyFaceRequest(ctx, http.MethodGet, "https://pan-yz.chaoxing.com/api/token/uservalid", nil, "")
	if err != nil {
		return ExamFaceResult{}, err
	}
	var token struct {
		Result bool   `json:"result"`
		Token  string `json:"_token"`
	}
	if err = json.Unmarshal(body, &token); err != nil {
		return ExamFaceResult{}, err
	}
	if !token.Result || token.Token == "" {
		return ExamFaceResult{}, errors.New("考试人脸云盘 token 获取失败")
	}
	first, err := cache.uploadExamFace(ctx, token.Token, photo)
	if err != nil {
		return ExamFaceResult{}, err
	}
	second, err := cache.uploadExamFace(ctx, token.Token, photo2)
	if err != nil {
		return ExamFaceResult{}, err
	}
	query := url.Values{"relationid": {examID}, "courseId": {courseID}, "classId": {classID}, "currentFaceId": {first}, "liveDetectionStatus": {"1"}, "cpi": {cpi}}
	body, err = cache.cxKittyFaceRequest(ctx, http.MethodGet, "https://mooc1-api.chaoxing.com/exam-ans/exam/phone/face-compare?"+query.Encode(), nil, "")
	if err != nil {
		return ExamFaceResult{}, err
	}
	var result struct {
		Status bool   `json:"status"`
		Msg    string `json:"msg"`
		Data   struct {
			FaceKey string `json:"facekey"`
			Detail  struct {
				Collect string `json:"collectObjectId"`
				Face    string `json:"faceObjectId"`
			} `json:"detail"`
		} `json:"data"`
	}
	if err = json.Unmarshal(body, &result); err != nil {
		return ExamFaceResult{}, err
	}
	if !result.Status || strings.TrimSpace(result.Data.FaceKey) == "" || result.Data.Detail.Collect == "" || result.Data.Detail.Face == "" {
		return ExamFaceResult{}, fmt.Errorf("考试人脸比对失败: %s", body)
	}
	eye := 0
	if rand.Intn(5) == 0 {
		eye = -1
	}
	detection, err := json.Marshal(map[string]any{
		"collectedFaceId": result.Data.Detail.Collect, "currentFaceId": result.Data.Detail.Face, "collectStatus": 1, "LiveDetectionStatus": 1,
		"extraData":                 map[string]any{"a_eye": []int{eye}, "a_score": 0, "f_extra": fmt.Sprintf("%d_0_-1_1_0", rand.Intn(5001)+5000), "ret": rand.Intn(6) + 100, "s_objectId": second, "s_score": float64(rand.Intn(19000001)+80000000) / 1e8},
		"ignoreLiveDetectionStatus": 1,
	})
	if err != nil {
		return ExamFaceResult{}, err
	}
	return ExamFaceResult{FaceKey: result.Data.FaceKey, DetectionResult: string(detection)}, nil
}
