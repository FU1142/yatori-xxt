package aggregation

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

func shouldTryWorkPageAdapter(err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, api.ErrRemoteWriteOutcomeUnknown) || errors.Is(err, ErrSliderCaptchaFailed) {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "解析作业入口失败") || strings.Contains(message, "解析作业题目失败") || strings.Contains(message, "enc error")
}

func workPageTarget(work *Work) string {
	return FirstNonEmpty(work.Params["dotaskurl"], work.RawURL)
}

func enterWorkPageAdapterContext(ctx context.Context, cache *api.Session, work *Work) error {
	html, pageURL, err := cache.FetchTaskPageHTMLContext(ctx, "work", workPageTarget(work))
	if err != nil {
		return err
	}
	candidate := *work
	if err := parseWorkPageAdapter(html, pageURL, &candidate); err != nil {
		return err
	}
	*work = candidate
	return nil
}

func parseWorkPageAdapter(html, pageURL string, work *Work) error {
	for _, blocked := range []string{"已过时效，不能操作", "作业已截止", "作业未开始", "尚未开始"} {
		if strings.Contains(html, blocked) {
			return fmt.Errorf("学习通限制: %s", blocked)
		}
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	if err != nil {
		return fmt.Errorf("解析作业页面失败: %w", err)
	}
	question, err := HtmlWorkQuestionTurnEntity(html)
	if err != nil {
		return err
	}
	page, err := url.Parse(pageURL)
	if err != nil || page.Scheme != "https" || page.Host != "mooc1-api.chaoxing.com" || page.Path != "/mooc-ans/work/phone/doHomeWork" {
		return errors.New("作业页面不是已验证的逐题页面地址")
	}
	form := doc.Find("form#submitTest").First()
	if form.Length() == 0 {
		return errors.New("作业页面缺少逐题表单 submitTest")
	}
	action, _ := form.Attr("action")
	method, _ := form.Attr("method")
	if !strings.EqualFold(method, "post") {
		return errors.New("作业页面使用不支持的表单方法")
	}
	if action == "#" || action == "" {
		if !regexp.MustCompile(`var\s+ajax_url\s*=\s*_HOST_CP2_\s*\+\s*["']/work/phone/doNormalHomeWorkSubmit\?tempSave=["']`).MatchString(html) {
			return errors.New("作业页面缺少已验证的逐题保存地址")
		}
		action = "/mooc-ans/work/phone/doNormalHomeWorkSubmit"
	}
	submitURL, err := page.Parse(action)
	if err != nil || submitURL.Scheme != "https" || submitURL.Host != "mooc1-api.chaoxing.com" || submitURL.Path != "/mooc-ans/work/phone/doNormalHomeWorkSubmit" || submitURL.User != nil {
		return errors.New("作业页面提交地址不是已验证的逐题保存地址")
	}
	if err := work.applyQuestionContext(&question); err != nil {
		return err
	}
	total := work.QuestionTotal
	if match := regexp.MustCompile(`共\s*(\d+)\s*题`).FindStringSubmatch(doc.Text() + " " + html); len(match) == 2 {
		total, _ = strconv.Atoi(match[1])
	}
	if total <= 0 {
		return errors.New("作业页面缺少总题数，不能按当前页题目数推测")
	}
	work.AnswerId = question.AnswerId
	work.Cpi = FirstNonEmpty(question.Cpi, page.Query().Get("cpi"), work.Cpi)
	work.Enc = FirstNonEmpty(question.Enc, page.Query().Get("enc"))
	work.SaveURL = submitURL.String()
	work.Referer = pageURL
	work.QuestionURL = pageURL
	work.QuestionTotal = total
	work.UsePageAdapter = true
	if work.Cpi == "" || work.Enc == "" {
		return errors.New("作业页面缺少 cpi 或 enc")
	}
	return nil
}
