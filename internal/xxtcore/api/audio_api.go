package api

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"time"
)

func (cache *Session) SubmitAudioProgressRequestContext(ctx context.Context, p *VideoPoint, playingTime int, isdrag int, retry int, lastErr error) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if retry < 0 {
		return "", lastErr
	}
	if lastErr != nil {
		if err := WaitForRetry(ctx, 250*time.Millisecond); err != nil {
			return "", err
		}
	}
	clipTime := "0_" + strconv.Itoa(p.Duration)
	hash := md5.Sum([]byte(fmt.Sprintf("[%s][%s][%s][%s][%d][%s][%d][%s]",
		p.ClassID, cache.UserID, p.JobID, p.ObjectID, playingTime*1000, "d_yHJ!$pdA~5", p.Duration*1000, clipTime)))
	enc := hex.EncodeToString(hash[:])

	params := url.Values{}
	params.Set("objectId", p.ObjectID)
	params.Set("clazzId", p.ClassID)
	params.Set("userid", cache.UserID)
	params.Set("jobid", p.JobID)
	params.Set("duration", strconv.Itoa(p.Duration))
	params.Set("otherInfo", p.OtherInfo)
	params.Set("courseId", p.CourseID)
	params.Set("dtype", "Audio")
	params.Set("view", "json")
	params.Set("playingTime", strconv.Itoa(playingTime))
	params.Set("isdrag", strconv.Itoa(isdrag))
	params.Set("enc", enc)
	params.Set("_dc", strconv.FormatInt(time.Now().UnixMilli(), 10))

	urlStr := "https://mooc1-api.chaoxing.com/mooc-ans/multimedia/log?" + params.Encode()

	client := cache.requestClient()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, urlStr, nil)

	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return "", err
	}
	req.Header.Add("User-Agent", GetUA("mobile"))
	req.Header.Add("X-Requested-With", "XMLHttpRequest")
	req.Header.Add("Accept-Language", "zh-CN,en-US;q=0.9")
	req.Header.Add("Accept", "*/*")
	req.Header.Add("Host", "mooc1-api.chaoxing.com")
	req.Header.Add("Connection", "keep-alive")
	for _, cookie := range cache.cookies {
		req.AddCookie(cookie)
	}

	res, err := client.Do(req)
	if err != nil {
		return cache.SubmitAudioProgressRequestContext(ctx, p, playingTime, isdrag, retry-1, err)
	}
	defer res.Body.Close()

	body, err := io.ReadAll(res.Body)
	if err != nil {
		return "", err
	}
	return string(body), nil
}
