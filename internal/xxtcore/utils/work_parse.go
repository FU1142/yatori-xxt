package utils

import "github.com/PuerkitoBio/goquery"

func ParseWorkInform(doc *goquery.Document) (map[string]interface{}, error) {
	dataMap := make(map[string]interface{})
	findList := []string{"userId", "courseId", "courseId", "classId", "api", "workAnswerId",
		"answerId", "totalQuestionNum", "fullScore", "knowledgeid", "oldSchoolId",
		"oldWorkId", "jobid", "workRelationId", "enc", "enc_work", "userId", "cpi",
		"workTimesEnc", "randomOptions", "cfid", "uploadEnc", "workId"}
	for _, find := range findList {
		doc.Find("input#" + find).Each(func(i int, s *goquery.Selection) {
			val, exists := s.Attr("value")
			if exists {
				dataMap[find] = val
			}
		})
	}
	doc.Find(".chapter-title").Each(func(i int, s *goquery.Selection) {
		val, exists := s.Attr("workname")
		if exists {
			dataMap["title"] = val
		}
		if dataMap["title"] == nil {
			dataMap["title"] = s.Text()
		}
	})
	return dataMap, nil
}
