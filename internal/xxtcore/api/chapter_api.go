package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/utils"
)

var (
	chapterEndpoint = "https://mooc1-api.chaoxing.com/gas/clazz"
	mArgRegex       = regexp.MustCompile(`mArg = ([^;]{6,})`)
)

const (
	chapterFields    = "id,bbsid,classscore,isstart,allowdownload,chatid,name,state,isfiled,visiblescore,hideclazz,begindate,forbidintoclazz,coursesetting.fields(id,courseid,hiddencoursecover,coursefacecheck),course.fields(id,belongschoolid,name,infocontent,objectid,app,bulletformat,mappingcourseid,imageurl,teacherfactor,jobcount,knowledge.fields(id,name,indexOrder,parentnodeid,status,isReview,layer,label,jobcount,begintime,endtime,attachment.fields(id,type,objectid,extension).type(video)))"
	appChapterFields = "id,name,state,isstart,isfiled,chatid,bbsid,studentcount,invitecode,course.fields(id,name,bbsid,imageurl,teacherfactor,mappingcourseid,bulletformat,knowledge.fields(id,name,indexOrder,optype,parentnodeid,label,layer,status,begintime,endtime,clickcount,finishcount,openlock,unfinishcount,newchapterrule,jobcount,isReview,attachment.fields(id,type,objectid,extension).type(video)))"
)

type chapterProfile struct{ name, fields, ua string }

func chapterProfiles() []chapterProfile {
	helperUA := "Dalvik/2.1.0 (Linux; U; Android 16; Pixel 9 Pro Build/BP4A.260205.002) (schild:" +
		MobileUASign("Pixel 9 Pro", "zh_CN", "6.7.4", "10940_314", IMEI) +
		") (device:Pixel 9 Pro) Language/zh_CN com.chaoxing.mobile/ChaoXingStudy_3_6.7.4_android_phone_10940_314 (@Kalimdor)_" + IMEI
	return []chapterProfile{
		{name: "Yatori Android", fields: chapterFields, ua: GetUA("mobile")},
		{name: "chaoxing_helper Android", fields: chapterFields, ua: helperUA},
		{name: "PassChaoxing 字段 / Yatori Android", fields: appChapterFields, ua: GetUA("mobile")},
	}
}

func (cache *Session) FetchChapterContext(ctx context.Context, cpi, key, retry int, lastErr error) (string, error) {
	if retry < 0 {
		return "", lastErr
	}
	var failures []error
	for _, profile := range chapterProfiles() {
		body, err := cache.pullChapterWithProfile(ctx, cpi, key, profile)
		if err == nil {
			return body, nil
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		failures = append(failures, fmt.Errorf("%s: %w", profile.name, err))
	}
	return "", errors.Join(failures...)
}

func (cache *Session) pullChapterWithProfile(ctx context.Context, cpi, key int, profile chapterProfile) (string, error) {
	params := url.Values{"id": {strconv.Itoa(key)}, "personid": {strconv.Itoa(cpi)}, "fields": {profile.fields}, "view": {"json"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, chapterEndpoint+"?"+params.Encode(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", profile.ua)
	req.Header.Set("Accept-Language", "zh_CN")
	addCookies(req, cache.cookies)
	res, err := cache.noRedirectRequestClient().Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 16<<20+1))
	if err != nil {
		return "", err
	}
	if len(body) > 16<<20 {
		return "", errors.New("课程章节响应过大")
	}
	if err := validateResponse("拉取课程章节", res, body); err != nil {
		return "", err
	}
	var payload struct {
		Data []struct {
			Course struct {
				Data []struct {
					Knowledge json.RawMessage `json:"knowledge"`
				} `json:"data"`
			} `json:"course"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", fmt.Errorf("课程章节 JSON 无效: %w", err)
	}
	if len(payload.Data) == 0 || len(payload.Data[0].Course.Data) == 0 || len(payload.Data[0].Course.Data[0].Knowledge) == 0 {
		return "", errors.New("课程章节响应缺少 knowledge")
	}
	utils.CookiesAddNoRepetition(&cache.cookies, res.Cookies())
	return string(body), nil
}

func mobileChapterHeaders() map[string]string {
	return map[string]string{
		"User-Agent":      GetUA("mobile"),
		"Accept-Language": " zh_CN",
		"Host":            " mooc1-api.chaoxing.com",
		"Connection":      " Keep-Alive",
		"Accept":          "*/*",
	}
}

func (cache *Session) FetchChapterCardDataContext(ctx context.Context, nodes []int, index, courseId, retry int, lastErr error) (string, error) {
	if index < 0 || index >= len(nodes) {
		return "", errors.New("章节索引越界")
	}
	body, err := cache.doGetRetry(ctx, func() string {
		values := url.Values{
			"id":       {strconv.Itoa(nodes[index])},
			"courseid": {strconv.Itoa(courseId)},
			"fields":   {"id,parentnodeid,indexorder,label,layer,name,begintime,createtime,lastmodifytime,status,jobUnfinishedCount,clickcount,openlock,card.fields(id,knowledgeid,title,knowledgeTitile,description,cardorder).contentcard(all)"},
			"view":     {"json"},
			"token":    {"4faa8662c59590c6f43ae9fe5b002b42"},
			"_time":    {strconv.FormatInt(time.Now().UnixMilli(), 10)},
		}
		return "https://mooc1-api.chaoxing.com/gas/knowledge?" + values.Encode()
	}, mobileChapterHeaders(), "拉取章节任务点卡片", retry, lastErr, true)
	if err != nil {
		return "", err
	}
	if strings.Contains(body, "请输入验证码") || strings.Contains(body, "请输入图片中的验证码") {
		return "", ErrImageCaptchaRequired
	}
	return body, nil
}

func (cache *Session) FetchChapterCardMetadataContext(ctx context.Context, clazzid, courseid, knowledgeid, cpi string, retry int, lastErr error) (string, error) {
	ctx = ensureCtx(ctx)
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if retry < 0 {
			return "", lastErr
		}
		urlStr := "https://mooc1.chaoxing.com/mooc-ans/knowledge/cards?clazzid=" + clazzid + "&courseid=" + courseid + "&knowledgeid=" + knowledgeid + "&num=0&ut=s&cpi=" + cpi + "&v=2025-0424-1038-3&mooc2=1&isMicroCourse=false&editorPreview=0"
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, urlStr, nil)
		if err != nil {
			return "", err
		}
		addHeaders(req, mobileChapterHeaders())
		addCookies(req, cache.cookies)
		res, err := cache.requestClient().Do(req)
		if err != nil {
			if waitErr := waitForRetry(ctx, time.Duration(retry*5)*time.Second); waitErr != nil {
				return "", waitErr
			}
			retry, lastErr = retry-1, err
			continue
		}
		body, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil {
			return "", err
		}
		if m := mArgRegex.FindStringSubmatch(string(body)); len(m) > 1 {
			return m[1], nil
		}
		utils.CookiesAddNoRepetition(&cache.cookies, res.Cookies())
		return string(body), nil
	}
}

func (cache *Session) OpenChapterRequestContext(ctx context.Context, courseId, clazzid, chapterId, cpi string, retry int, lastErr error) error {
	_, err := cache.doGetRetry(ctx, func() string {
		return "https://mooc1.chaoxing.com/mooc-ans/mycourse/studentstudyAjax?courseId=" + courseId + "&clazzid=" + clazzid + "&chapterId=" + chapterId + "&cpi=" + cpi + "&verificationcode=&mooc2=1&toComputer=false&microTopicId=0"
	}, map[string]string{
		"User-Agent": GetUA("mobile"),
		"Accept":     "*/*",
		"Host":       "mooc1.chaoxing.com",
		"Connection": "keep-alive",
	}, "打开章节", retry, lastErr, false)
	return err
}
