package api

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/utils"
)

const maxVideoSubmitRetry = 8

func ensureCtx(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

func addHeaders(req *http.Request, headers map[string]string) {
	for k, v := range headers {
		req.Header.Add(k, v)
	}
}

func addCookies(req *http.Request, cookies []*http.Cookie) {
	for _, c := range cookies {
		req.AddCookie(c)
	}
}

func (cache *Session) doGetRetry(ctx context.Context, buildURL func() string, headers map[string]string, op string, retry int, lastErr error, mergeCookies bool) (string, error) {
	ctx = ensureCtx(ctx)
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if retry < 0 {
			return "", lastErr
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, buildURL(), nil)
		if err != nil {
			return "", err
		}
		addHeaders(req, headers)
		addCookies(req, cache.cookies)
		res, err := cache.requestClient().Do(req)
		if err != nil {
			if waitErr := waitForRetry(ctx, time.Duration(retry*5)*time.Second); waitErr != nil {
				return "", waitErr
			}
			retry, lastErr = retry-1, err
			continue
		}
		if res.StatusCode != http.StatusOK {
			res.Body.Close()
			if waitErr := waitForRetry(ctx, time.Duration(retry*5)*time.Second); waitErr != nil {
				return "", waitErr
			}
			retry, lastErr = retry-1, &RemoteError{Operation: op, StatusCode: res.StatusCode, ContentType: res.Header.Get("Content-Type")}
			continue
		}
		body, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil {
			return "", err
		}
		if mergeCookies {
			utils.CookiesAddNoRepetition(&cache.cookies, res.Cookies())
		}
		return string(body), nil
	}
}

func (cache *Session) FetchChapterCardContext(ctx context.Context, classId, courseId, knowledgeId, cardIndex, cpi, retry int, lastErr error) (string, error) {
	ctx = ensureCtx(ctx)
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if retry < 0 {
		return "", lastErr
	}
	params := url.Values{
		"clazzid":     {strconv.Itoa(classId)},
		"courseid":    {strconv.Itoa(courseId)},
		"knowledgeid": {strconv.Itoa(knowledgeId)},
		"num":         {strconv.Itoa(cardIndex)},
		"isPhone":     {"1"},
		"control":     {"true"},
		"cpi":         {strconv.Itoa(cpi)},
	}
	client := *cache.requestClient()
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("太多重定向")
		}
		if len(via) > 0 {
			addCookies(req, via[0].Cookies())
		}
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://mooc1-api.chaoxing.com/knowledge/cards?"+params.Encode(), nil)
	if err != nil {
		utils.Print(utils.INFO, err.Error())
		return "", err
	}
	addCookies(req, cache.cookies)
	addHeaders(req, map[string]string{
		"User-Agent": GetUA("mobile"),
		"Accept":     "*/*",
		"Host":       "mooc1-api.chaoxing.com",
		"Connection": "keep-alive",
	})
	return cache.fetchCardResource(ctx, &client, req, retry, "拉取章节卡片", true)
}

func (cache *Session) FetchVideoSession(ctx context.Context, p *VideoPoint, retry int, lastErr error) (string, error) {
	ctx = ensureCtx(ctx)
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if retry < 0 {
		return "", lastErr
	}
	params := url.Values{
		"k":    {strconv.Itoa(p.FID)},
		"flag": {"normal"},
		"_dc":  {strconv.FormatInt(time.Now().UnixNano()/1e6, 10)},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("https://mooc1-api.chaoxing.com/ananas/status/%s?%s", p.ObjectID, params.Encode()), nil)
	if err != nil {
		return "", err
	}
	addHeaders(req, map[string]string{
		"Host":             " mooc1-api.chaoxing.com",
		"Connection":       " keep-alive",
		"User-Agent":       GetUA("mobile"),
		"X-Requested-With": " XMLHttpRequest",
		"Accept":           " */*",
		"Sec-Fetch-Site":   " same-origin",
		"Sec-Fetch-Mode":   " cors",
		"Sec-Fetch-Dest":   " empty",
		"Referer":          " https://mooc1-api.chaoxing.com/ananas/modules/video/index_wap.html?v=372024-1121-1947",
		"Accept-Language":  " zh-CN,zh;q=0.9,en-US;q=0.8,en;q=0.7",
	})
	addCookies(req, cache.cookies)
	return cache.fetchCardResource(ctx, cache.requestClient(), req, retry, "拉取视频元数据", false)
}

func (cache *Session) submitVideoProgress(ctx context.Context, p *VideoPoint, playingTime, isdrag, retry int, lastErr error, view, ua string, filter bool) (string, error) {
	for {
		if retry < 0 {
			return "", lastErr
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if retry > maxVideoSubmitRetry {
			retry = maxVideoSubmitRetry
		}
		if lastErr != nil {
			if err := waitForRetry(ctx, 250*time.Millisecond); err != nil {
				return "", err
			}
		}
		clipTime := fmt.Sprintf("0_%d", p.Duration)
		hash := md5.Sum([]byte(fmt.Sprintf("[%s][%s][%s][%s][%d][%s][%d][%s]",
			p.ClassID, cache.UserID, p.JobID, p.ObjectID, playingTime*1000, "d_yHJ!$pdA~5", p.Duration*1000, clipTime)))
		urlStr := "https://mooc1.chaoxing.com/mooc-ans/multimedia/log/a/" + p.Cpi + "/" + p.DToken +
			"?clazzId=" + p.ClassID + "&playingTime=" + strconv.Itoa(playingTime) +
			"&duration=" + strconv.Itoa(p.Duration) + "&clipTime=" + clipTime +
			"&objectId=" + p.ObjectID + "&otherInfo=" + p.OtherInfo +
			"&courseId=" + p.CourseID + "&jobid=" + p.JobID + "&userid=" + cache.UserID +
			"&isdrag=" + strconv.Itoa(isdrag) + "&view=" + view + "&enc=" + hex.EncodeToString(hash[:]) +
			"&rt=" + fmt.Sprintf("%.2f", p.RT) + "&videoFaceCaptureEnc=" + p.VideoFaceCaptureEnc +
			"&dtype=Video&_t=" + strconv.FormatInt(time.Now().UnixMilli(), 10) +
			"&attDuration=" + strconv.Itoa(p.Duration) + "&attDurationEnc=" + p.AttDurationEnc
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, urlStr, nil)
		if err != nil {
			return "", err
		}
		addHeaders(req, map[string]string{
			"User-Agent":         ua,
			"Sec-Ch-Ua-Platform": "Windows",
			"Accept":             "*/*",
			"Host":               "mooc1.chaoxing.com",
			"Connection":         "keep-alive",
			"Content-Type":       "application/json",
			"Sec-Fetch-Site":     "same-origin",
			"Sec-Fetch-Mode":     " cors",
			"Sec-Fetch-Dest":     " empty",
			"Pragam":             "no-cache",
		})
		cache.cookies = append(cache.cookies,
			&http.Cookie{Name: "fanyamoocs", Value: "11401F839C536D9E"},
			&http.Cookie{Name: "thirdRegist", Value: "0"},
			&http.Cookie{Name: "videojs_id", Value: "1778753"},
		)
		cookies := cache.cookies
		if filter {
			cookies = utils.CookiesFiltration([]string{"fid", "k8s", "route", "fanyamoocs", "_uid", "UID", "vc3", "uf", "cx_p_token", "p_auth_token", "xxtenc", "DSSTASH_LOG", "jrose", "thirdRegist", "videojs_id"}, cache.cookies)
		}
		addCookies(req, cookies)
		res, err := cache.requestClient().Do(req)
		if err != nil {
			utils.Print(utils.DEBUG, err.Error())
			retry, lastErr = retry-1, err
			continue
		}
		body, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil {
			return string(body), fmt.Errorf("读取视频提交响应失败: %w; response: %s", err, body)
		}
		if res.StatusCode != http.StatusOK {
			retry, lastErr = retry-1, &RemoteError{
				Operation: "提交视频进度", StatusCode: res.StatusCode, ContentType: res.Header.Get("Content-Type"), BodySummary: responseSummary(body),
			}
			continue
		}
		utils.CookiesAddNoRepetition(&cache.cookies, res.Cookies())
		return string(body), nil
	}
}

func (cache *Session) SubmitVideoProgressRequestContext(ctx context.Context, p *VideoPoint, playingTime, isdrag, retry int, lastErr error) (string, error) {
	return cache.submitVideoProgress(ctx, p, playingTime, isdrag, retry, lastErr, "pc", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/139.0.0.0 Safari/537.36 Edg/139.0.0.0", false)
}

func (cache *Session) SubmitVideoProgressWebRequestContext(ctx context.Context, p *VideoPoint, playingTime, isdrag, retry int, lastErr error) (string, error) {
	return cache.submitVideoProgress(ctx, p, playingTime, isdrag, retry, lastErr, "json", GetUA("mobile"), true)
}

func (cache *Session) WorkFetchQuestionContext(ctx context.Context, p *WorkPoint, retry int, lastErr error) (string, error) {
	response, err := cache.WorkFetchQuestionResponseContext(ctx, p, retry, lastErr)
	if err != nil {
		return "", err
	}
	return response.Body, nil
}

func (cache *Session) readChapterWorkResponse(res *http.Response, endpoint, prefix string, checkUnavailable bool) (ChapterWorkQuestionResponse, error) {
	response := ChapterWorkQuestionResponse{StatusCode: res.StatusCode, Header: res.Header.Clone(), Endpoint: endpoint}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxChapterWorkQuestionResponseBytes+1))
	if len(body) > maxChapterWorkQuestionResponseBytes {
		body = body[:maxChapterWorkQuestionResponseBytes]
		response.BodyTruncated = true
	}
	response.Body = string(body)
	if err != nil {
		return response, fmt.Errorf("读取%s响应失败: %w", prefix, err)
	}
	if response.BodyTruncated {
		return response, errors.New(prefix + "响应过大，已截断")
	}
	if res.StatusCode < http.StatusOK || res.StatusCode >= http.StatusMultipleChoices {
		return response, &RemoteError{Operation: prefix + "接口返回", StatusCode: res.StatusCode, ContentType: res.Header.Get("Content-Type"), BodySummary: responseSummary(body)}
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return response, errors.New(prefix + "接口返回空响应")
	}
	if checkUnavailable && strings.Contains(response.Body, `<p class="blankTips">无效的权限,code=2</p>`) {
		return response, fmt.Errorf("%w: %s", ErrChapterQuestionUnavailable, body)
	}
	utils.CookiesAddNoRepetition(&cache.cookies, res.Cookies())
	return response, nil
}

func (cache *Session) WorkFetchQuestionResponseContext(ctx context.Context, p *WorkPoint, retry int, lastErr error) (ChapterWorkQuestionResponse, error) {
	ctx = ensureCtx(ctx)
	if err := ctx.Err(); err != nil {
		return ChapterWorkQuestionResponse{}, err
	}
	if retry < 0 {
		return ChapterWorkQuestionResponse{}, lastErr
	}
	workID := p.WorkID
	if p.SchoolID != "" && p.SchoolID != "0" {
		workID = p.SchoolID + "-" + p.WorkID
	}
	params := url.Values{
		"courseid":     {p.CourseID},
		"workid":       {workID},
		"jobid":        {p.JobID},
		"needRedirect": {"true"},
		"knowledgeid":  {strconv.Itoa(p.KnowledgeID)},
		"userid":       {cache.SessionPUID()},
		"ut":           {"s"},
		"clazzId":      {p.ClassID},
		"cpi":          {p.Cpi},
		"ktoken":       {p.KToken},
		"enc":          {p.Enc},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://mooc1-api.chaoxing.com/android/mworkspecial?"+params.Encode(), nil)
	if err != nil {
		return ChapterWorkQuestionResponse{}, err
	}
	setCxKittyHeaders(req)
	addHeaders(req, map[string]string{"Accept": "*/*", "Host": "mooc1-api.chaoxing.com", "Connection": "keep-alive"})
	addCookies(req, cache.cookies)
	res, err := cache.requestClient().Do(req)
	if err != nil {
		if waitErr := waitForRetry(ctx, time.Duration(retry*5)*time.Second); waitErr != nil {
			return ChapterWorkQuestionResponse{}, waitErr
		}
		return cache.WorkFetchQuestionResponseContext(ctx, p, retry-1, err)
	}
	defer res.Body.Close()
	endpoint := "/android/mworkspecial"
	if res.Request != nil && res.Request.URL != nil {
		endpoint = res.Request.URL.Path
	}
	return cache.readChapterWorkResponse(res, endpoint, "章节测试题目", true)
}

func (cache *Session) FetchChapterWorkQuestionContext(ctx context.Context, p *WorkPoint) (string, error) {
	response, err := cache.FetchChapterWorkQuestionResponseContext(ctx, p)
	if err != nil {
		return "", err
	}
	return response.Body, nil
}

func (cache *Session) FetchChapterWorkQuestionResponseContext(ctx context.Context, p *WorkPoint) (ChapterWorkQuestionResponse, error) {
	ctx = ensureCtx(ctx)
	response, err := cache.WorkFetchQuestionResponseContext(ctx, p, 0, nil)
	var remoteErr *RemoteError
	if err != nil && ctx.Err() == nil && (errors.Is(err, ErrChapterQuestionUnavailable) ||
		(errors.As(err, &remoteErr) && remoteErr.StatusCode == http.StatusNotFound)) {
		alternateResponse, alternateErr := cache.fetchChapterWorkAlternateResponseContext(ctx, p)
		if alternateErr != nil && strings.TrimSpace(alternateResponse.Body) == "" && strings.TrimSpace(response.Body) != "" {
			return response, fmt.Errorf("备用章节测试题目接口失败: %w", alternateErr)
		}
		return alternateResponse, alternateErr
	}
	return response, err
}

func (cache *Session) fetchChapterWorkAlternateResponseContext(ctx context.Context, p *WorkPoint) (ChapterWorkQuestionResponse, error) {
	if err := ctx.Err(); err != nil {
		return ChapterWorkQuestionResponse{}, err
	}
	params := url.Values{
		"workId":      {p.WorkID},
		"courseId":    {p.CourseID},
		"clazzId":     {p.ClassID},
		"knowledgeId": {strconv.Itoa(p.KnowledgeID)},
		"jobId":       {""},
		"enc":         {p.Enc},
		"cpi":         {p.Cpi},
		"originJobId": {p.JobID},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://mooc1-api.chaoxing.com/mooc-ans/work/phone/work?"+params.Encode(), nil)
	if err != nil {
		return ChapterWorkQuestionResponse{}, err
	}
	addHeaders(req, map[string]string{"User-Agent": GetUA("mobile"), "Accept": "*/*", "Host": "mooc1-api.chaoxing.com", "Connection": "keep-alive"})
	addCookies(req, cache.cookies)
	res, err := cache.requestClient().Do(req)
	if err != nil {
		return ChapterWorkQuestionResponse{}, err
	}
	defer res.Body.Close()
	return cache.readChapterWorkResponse(res, "/mooc-ans/work/phone/work", "备用章节测试题目", false)
}

func (cache *Session) submitDocOrBook(ctx context.Context, base string, p *DocumentPoint, op string, retry int, lastErr error) (string, error) {
	return cache.doGetRetry(ctx, func() string {
		params := url.Values{
			"jobid":       {p.JobID},
			"knowledgeid": {strconv.Itoa(p.KnowledgeID)},
			"courseid":    {p.CourseID},
			"clazzid":     {p.ClassID},
			"jtoken":      {p.Jtoken},
			"_dc":         {strconv.FormatInt(time.Now().UnixMilli(), 10)},
		}
		return base + "?" + params.Encode()
	}, map[string]string{
		"User-Agent":         GetUA("mobile"),
		"Sec-Ch-Ua-Platform": "Windows",
		"Accept":             "*/*",
		"Host":               "mooc1.chaoxing.com",
		"Connection":         "keep-alive",
		"Content-Type":       " application/json",
	}, op, retry, lastErr, true)
}

func (cache *Session) SubmitDocumentProgressRequestContext(ctx context.Context, p *DocumentPoint, retry int, lastErr error) (string, error) {
	return cache.submitDocOrBook(ctx, "https://mooc1.chaoxing.com/ananas/job/document", p, "提交文档进度", retry, lastErr)
}

func (cache *Session) SubmitBookProgressRequestContext(ctx context.Context, p *DocumentPoint, retry int, lastErr error) (string, error) {
	return cache.submitDocOrBook(ctx, "https://mooc1.chaoxing.com/ananas/job", p, "提交书籍进度", retry, lastErr)
}

func (cache *Session) SubmitReadProgressRequestContext(ctx context.Context, p *DocumentPoint, retry int, lastErr error) (string, error) {
	ctx = ensureCtx(ctx)
	if err := ctx.Err(); err != nil {
		return "", err
	}
	urlStr := fmt.Sprintf("https://mooc1-api.chaoxing.com/ananas/job/readv2?jobid=%s&knowledgeid=%d&courseid=%s&clazzid=%s&jtoken=%s&checkMicroTopic=true&microTopicId=0&_dc=%d",
		p.JobID, p.KnowledgeID, p.CourseID, p.ClassID, p.Jtoken, time.Now().UnixMilli())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, urlStr, nil)
	if err != nil {
		return "", err
	}
	addHeaders(req, map[string]string{
		"User-Agent":       GetUA("mobile"),
		"X-Requested-With": "XMLHttpRequest",
		"Accept-Language":  "zh-CN,en-US;q=0.9",
		"Accept":           "*/*",
		"Host":             "mooc1-api.chaoxing.com",
		"Connection":       "keep-alive",
	})
	addCookies(req, cache.cookies)
	res, err := cache.requestClient().Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	return string(body), err
}

func moocDefaultHeaders(host string) map[string]string {
	return map[string]string{"User-Agent": utils.DefaultUserAgent, "Accept": "*/*", "Host": host, "Connection": "keep-alive"}
}

func (cache *Session) SubmitHyperlinkProgressRequestContext(ctx context.Context, p *HyperlinkPoint, retry int, lastErr error) (string, error) {
	return cache.doGetRetry(ctx, func() string {
		return fmt.Sprintf("https://mooc1.chaoxing.com/ananas/job/hyperlink?jobid=%s&knowledgeid=%d&courseid=%s&clazzid=%s&jtoken=%s&checkMicroTopic=true&microTopicId=undefined&_dc=%d",
			p.JobID, p.KnowledgeID, p.CourseID, p.ClassID, p.Jtoken, time.Now().UnixMilli())
	}, moocDefaultHeaders("mooc1.chaoxing.com"), "提交外链进度", retry, lastErr, false)
}

func (cache *Session) FetchLiveInfoRequestContext(ctx context.Context, p *LivePoint, retry int, lastErr error) (string, error) {
	return cache.doGetRetry(ctx, func() string {
		return fmt.Sprintf("https://mooc1.chaoxing.com/ananas/live/liveinfo?liveid=%s&userid=%s&clazzid=%s&knowledgeid=%d&courseid=%s&jobid=%s&ut=s",
			p.LiveId, p.UserId, p.ClassID, p.KnowledgeID, p.CourseID, p.JobID)
	}, moocDefaultHeaders("mooc1.chaoxing.com"), "获取直播信息", retry, lastErr, false)
}

func (cache *Session) CreateLiveRelationRequestContext(ctx context.Context, p *LivePoint, retry int, lastErr error) (string, error) {
	return cache.doGetRetry(ctx, func() string {
		return fmt.Sprintf("https://mooc1.chaoxing.com/mooc-ans/live/relation?courseid=%s&knowledgeid=%d&ut=s&jobid=%s&aid=%s",
			p.CourseID, p.KnowledgeID, p.JobID, p.Aid)
	}, moocDefaultHeaders("mooc1.chaoxing.com"), "创建直播关系", retry, lastErr, true)
}

func (cache *Session) SubmitLiveProgressRequestContext(ctx context.Context, p *LivePoint, retry int, lastErr error) (string, error) {
	return cache.doGetRetry(ctx, func() string {
		return fmt.Sprintf("https://zhibo.chaoxing.com/saveTimePc?streamName=%s&vdoid=%s&userId=%s&isStart=1&t=%d&courseId=%s",
			p.StreamName, p.Vdoid, p.UserId, time.Now().UnixMilli(), p.CourseID)
	}, moocDefaultHeaders("zhibo.chaoxing.com"), "提交直播进度", retry, lastErr, true)
}
