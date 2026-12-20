package api

import (
	"errors"
	"fmt"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/utils"
	"iter"
	"log"
	"net/http"
	"strconv"
	"strings"
)

type PointValue interface {
	GetType() CardType
	IsSetted() bool
}

type Point struct {
	VideoPoint     `json:"PointVideoDto"`
	WorkPoint      `json:"PointWorkDto"`
	DocumentPoint  `json:"PointDocumentDto"`
	HyperlinkPoint `json:"PointHyperlinkDto"`
	LivePoint      `json:"PointLiveDto"`
	BBSPoint       `json:"PointBBsDto"`
}

type VideoPoint struct {
	CardIndex           int
	CourseID, ClassID   string
	KnowledgeID         int
	Cpi, ObjectID       string
	IsPassed            bool
	FID                 int
	DToken              string
	PlayTime, Duration  int
	JobID, OtherInfo    string
	Title               string
	RT                  float64
	VideoFaceCaptureEnc string
	RandomCaptureTime   string
	AttDurationEnc      string
	Enc                 string
	Logger              *log.Logger
	PUID, Mid           string
	IsJob               bool
	VideoSession        *VideoSession `json:"Session"`
	Type                CardType
	IsSet               bool
	Attachment          interface{}
}

type WorkPoint struct {
	CardIndex         int
	CourseID, ClassID string
	KnowledgeID       int
	Cpi, WorkID       string
	SchoolID, JobID   string
	PUID, KToken, Enc string
	IsJob             bool
	Type              CardType
	IsSet             bool
}

type HyperlinkPoint struct {
	CardIndex         int
	CourseID, ClassID string
	KnowledgeID       int
	Cpi, ObjectID     string
	Title, JobID      string
	Jtoken            string
	LinkType          int
	Type              CardType
	IsSet             bool
}

type LivePoint struct {
	CardIndex                                        int
	CourseID, ClassID                                string
	KnowledgeID                                      int
	Cpi, UserId                                      string
	Live                                             bool
	LiveId, Vdoid, Mid, Title, JobID, StreamName     string
	LiveStatusStr                                    string
	LiveStatusCode, VideoDuration                    int
	Aid                                              string
	Type                                             CardType
	Module                                           string
	IsJob                                            bool
	AuthEnc, LiveDragEnc, LiveSetEnc, OtherInfo, Enc string
	LiveSwDsEnc                                      string
	VideoCompletePercent                             float64
	IsSet                                            bool
}

type BBSPoint struct {
	CardIndex                         int
	CourseID, ClassID                 string
	KnowledgeID                       int
	Cpi, UserId, Mid, Title, JobID    string
	Type                              CardType
	Module                            string
	IsJob                             bool
	AuthEnc, OtherInfo, Enc           string
	AllowViewReply                    int
	Detail, ReplyTimes, ReplayWordNum string
	EndTime                           string
	IsSet                             bool
}

type DocumentPoint struct {
	CardIndex         int
	CourseID, ClassID string
	KnowledgeID       int
	Cpi               string
	Read              bool
	ObjectID, Title   string
	JobID, Jtoken     string
	IsJob             bool
	Type              CardType
	IsSet             bool
}

type VideoSession struct {
	Client *http.Client
	Acc    *Account
}

type Account struct {
	PUID string
}

func (p *Point) All() iter.Seq[PointValue] {
	return func(yield func(PointValue) bool) {
		for _, v := range []PointValue{p.VideoPoint, p.WorkPoint, p.DocumentPoint, p.HyperlinkPoint, p.LivePoint, p.BBSPoint} {
			if !yield(v) {
				return
			}
		}
	}
}

func ParsePoints(pointDTOs []Point) (videoDTOs []VideoPoint, workDTOs []WorkPoint, documentDTOs []DocumentPoint, hyperlinkDTOs []HyperlinkPoint, liveDTOs []LivePoint, bbsDTOs []BBSPoint) {
	for i, card := range pointDTOs {
		utils.Print(utils.DEBUG, strconv.Itoa(i))
		for dto := range card.All() {
			if !dto.IsSetted() {
				continue
			}
			switch v := dto.(type) {
			case VideoPoint:
				videoDTOs = append(videoDTOs, v)
			case WorkPoint:
				workDTOs = append(workDTOs, v)
			case DocumentPoint:
				documentDTOs = append(documentDTOs, v)
			case HyperlinkPoint:
				hyperlinkDTOs = append(hyperlinkDTOs, v)
			case LivePoint:
				liveDTOs = append(liveDTOs, v)
			case BBSPoint:
				bbsDTOs = append(bbsDTOs, v)
			}
		}
	}
	return
}

func (v VideoPoint) GetType() CardType     { return v.Type }
func (v VideoPoint) IsSetted() bool        { return v.IsSet }
func (w WorkPoint) GetType() CardType      { return w.Type }
func (w WorkPoint) IsSetted() bool         { return w.IsSet }
func (d DocumentPoint) GetType() CardType  { return d.Type }
func (d DocumentPoint) IsSetted() bool     { return d.IsSet }
func (d HyperlinkPoint) GetType() CardType { return d.Type }
func (d HyperlinkPoint) IsSetted() bool    { return d.IsSet }
func (d LivePoint) GetType() CardType      { return d.Type }
func (d LivePoint) IsSetted() bool         { return d.IsSet }
func (d BBSPoint) GetType() CardType       { return d.Type }
func (d BBSPoint) IsSetted() bool          { return d.IsSet }

func recoverAttachmentDetection(kind string, detected *bool, err *error) {
	if recovered := recover(); recovered != nil {
		*detected = false
		*err = fmt.Errorf("%s Attachment 数据结构异常: %v", kind, recovered)
	}
}

func parseAttachmentRoot(kind string, attachment interface{}) (map[string]interface{}, []interface{}, error) {
	root, ok := attachment.(map[string]interface{})
	if !ok {
		return nil, nil, fmt.Errorf("%s Attachment 根节点类型异常: %T", kind, attachment)
	}
	atts, ok := root["attachments"].([]interface{})
	if !ok {
		return nil, nil, errors.New("invalid attachment structure")
	}
	return root, atts, nil
}

func mapStr(m map[string]interface{}, k string) string {
	v, _ := m[k].(string)
	return v
}

func mapBool(m map[string]interface{}, k string) bool {
	v, _ := m[k].(bool)
	return v
}

func setStr(dst *string, m map[string]interface{}, k string) {
	if v, ok := m[k].(string); ok {
		*dst = v
	}
}

func strOrInt(v interface{}) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.Itoa(int(x))
	default:
		return ""
	}
}

func (p *VideoPoint) AttachmentsDetection(attachment interface{}) (detected bool, err error) {
	defer recoverAttachmentDetection("视频", &detected, &err)
	root, atts, err := parseAttachmentRoot("视频", attachment)
	if err != nil {
		return false, err
	}
	for _, a := range atts {
		att, ok := a.(map[string]interface{})
		if !ok {
			return false, fmt.Errorf("视频 Attachment 子项类型异常: %T", a)
		}
		prop, ok := att["property"].(map[string]interface{})
		if !ok {
			return false, errors.New("invalid property structure")
		}
		objectid := prop["objectid"]
		if objectid == nil {
			continue
		}
		jobid := strOrInt(prop["jobid"])
		if v := strOrInt(prop["_jobid"]); v != "" {
			jobid = v
		}
		if objectid != p.ObjectID || p.JobID != jobid {
			continue
		}
		otherInfoValue, ok := att["otherInfo"].(string)
		if !ok {
			return false, fmt.Errorf("视频 Attachment otherInfo 类型异常: %T", att["otherInfo"])
		}
		p.OtherInfo = strings.SplitN(otherInfoValue, "&", 2)[0]
		p.IsPassed = mapBool(att, "isPassed")
		rt := 0.0
		if rtObj, ok := prop["rt"]; ok {
			if n, ok := rtObj.(float64); ok {
				rt = n
			}
			if s, ok := rtObj.(string); ok {
				if v, err := strconv.ParseFloat(s, 64); err == nil {
					rt = v
				}
			}
		} else {
			rt = 0.9
		}
		p.Mid = mapStr(att, "mid")
		if v, ok := att["randomCaptureTime"].(string); ok {
			p.RandomCaptureTime = v
		} else {
			p.RandomCaptureTime = "0"
		}
		p.AttDurationEnc = mapStr(att, "attDurationEnc")
		p.VideoFaceCaptureEnc = mapStr(att, "videoFaceCaptureEnc")
		p.IsJob = mapBool(att, "job")
		p.RT = rt
		p.Attachment = att
		jobIDValue, exists := prop["jobid"]
		if !exists {
			jobIDValue = prop["_jobid"]
		}
		switch value := jobIDValue.(type) {
		case string:
			p.JobID = value
		case float64:
			p.JobID = strconv.FormatFloat(value, 'f', -1, 64)
		default:
			return false, fmt.Errorf("invalid jobid structure: type=%T value=%v", jobIDValue, jobIDValue)
		}
		break
	}
	if p.Attachment == nil {
		if p.Logger != nil {
			p.Logger.Println("Failed to locate resource")
		}
		return false, nil
	}
	defaults, ok := root["defaults"].(map[string]interface{})
	if !ok {
		return false, errors.New("invalid defaults structure")
	}
	fidValue, ok := defaults["fid"].(string)
	if !ok {
		return false, fmt.Errorf("视频 Attachment defaults.fid 类型异常: %T", defaults["fid"])
	}
	fid, err := strconv.Atoi(fidValue)
	if err != nil {
		return false, fmt.Errorf("视频 Attachment defaults.fid 无效: %w", err)
	}
	p.FID = fid
	userid, ok := defaults["userid"].(string)
	if !ok {
		return false, fmt.Errorf("视频 Attachment defaults.userid 类型异常: %T", defaults["userid"])
	}
	p.PUID = userid
	return true, nil
}

func (p *WorkPoint) AttachmentsDetection(attachment interface{}) (detected bool, err error) {
	defer recoverAttachmentDetection("作业", &detected, &err)
	root, atts, err := parseAttachmentRoot("作业", attachment)
	if err != nil {
		return false, err
	}
	var flag bool
	for _, a := range atts {
		att, _ := a.(map[string]interface{})
		prop, ok := att["property"].(map[string]interface{})
		if !ok {
			return false, errors.New("invalid property structure")
		}
		if workId := strOrInt(prop["workid"]); workId != "" && workId == p.WorkID {
			p.Enc = att["enc"].(string)
			if att["job"] != nil {
				flag = att["job"].(bool)
			}
			break
		}
	}
	defaults, ok := root["defaults"].(map[string]interface{})
	if !ok {
		return false, errors.New("invalid defaults structure")
	}
	p.KToken = defaults["ktoken"].(string)
	p.PUID = defaults["userid"].(string)
	return flag, nil
}

func (p *DocumentPoint) AttachmentsDetection(attachment interface{}) (detected bool, err error) {
	defer recoverAttachmentDetection("文档", &detected, &err)
	_, atts, err := parseAttachmentRoot("文档", attachment)
	if err != nil {
		return false, err
	}
	for _, a := range atts {
		att, _ := a.(map[string]interface{})
		typeStr := ""
		if att["type"] != nil {
			typeStr = att["type"].(string)
		} else if att["property"] != nil && att["property"].(map[string]interface{})["module"] != nil {
			typeStr = att["property"].(map[string]interface{})["module"].(string)
		}
		if typeStr != "" && typeStr != "insertbook" && typeStr != "document" && typeStr != "insertdoc" && typeStr != "read" {
			continue
		}
		prop, ok := att["property"].(map[string]interface{})
		if !ok {
			return false, errors.New("invalid property structure")
		}
		objectid, jobid := prop["objectid"], prop["jobid"]
		switch typeStr {
		case "", "insertbook":
			if typeStr == "" {
				if prop["name"] != nil {
					p.Title = prop["name"].(string)
				}
				if jobid != nil {
					p.JobID = jobid.(string)
				}
			}
			if att["jtoken"] != nil {
				p.Jtoken = att["jtoken"].(string)
			}
			p.IsJob = att["job"] != nil && att["job"].(bool)
			if prop["bookname"] != nil {
				p.Title = prop["bookname"].(string)
			}
		case "document", "insertdoc":
			if att["job"] != nil {
				p.IsJob = att["job"].(bool)
			}
			if objectid == p.ObjectID {
				p.Title = prop["name"].(string)
				p.Jtoken = att["jtoken"].(string)
			}
		case "read":
			if att["job"] != nil {
				p.IsJob = att["job"].(bool)
			}
			if jobid == p.JobID {
				p.Title = prop["title"].(string)
				p.Jtoken = att["jtoken"].(string)
			}
			if jobid != nil && p.JobID == jobid {
				return true, nil
			}
			continue
		}
		if (p.ObjectID != "" && objectid == p.ObjectID) || (jobid != nil && p.JobID == jobid) {
			break
		}
	}
	return true, nil
}

func (p *HyperlinkPoint) AttachmentsDetection(attachment interface{}) (detected bool, err error) {
	defer recoverAttachmentDetection("外链", &detected, &err)
	_, atts, err := parseAttachmentRoot("外链", attachment)
	if err != nil {
		return false, err
	}
	for _, a := range atts {
		att, _ := a.(map[string]interface{})
		if att["jobid"] == nil || att["jobid"].(string) != p.JobID {
			continue
		}
		prop, ok := att["property"].(map[string]interface{})
		if !ok {
			return false, errors.New("invalid property structure")
		}
		p.Title = prop["title"].(string)
		if prop["jobid"] != nil {
			p.JobID = prop["jobid"].(string)
		}
		if att["jtoken"] != nil {
			p.Jtoken = att["jtoken"].(string)
		}
		return true, nil
	}
	return true, nil
}

func (p *LivePoint) AttachmentsDetection(attachment interface{}) (detected bool, err error) {
	defer recoverAttachmentDetection("直播", &detected, &err)
	_, atts, err := parseAttachmentRoot("直播", attachment)
	if err != nil {
		return false, err
	}
	for _, a := range atts {
		att, _ := a.(map[string]interface{})
		setStr(&p.AuthEnc, att, "authEnc")
		setStr(&p.LiveDragEnc, att, "liveDragEnc")
		setStr(&p.LiveSetEnc, att, "liveSetEnc")
		setStr(&p.OtherInfo, att, "otherInfo")
		setStr(&p.Enc, att, "enc")
		setStr(&p.LiveSwDsEnc, att, "liveSwDsEnc")
		p.IsJob = mapBool(att, "job")
		if aid, ok := att["aid"].(float64); ok {
			p.Aid = strconv.FormatInt(int64(aid), 10)
		}
		if att["jobid"] != nil && att["jobid"].(string) == p.JobID {
			return true, nil
		}
	}
	return true, nil
}

func (p *BBSPoint) AttachmentsDetection(attachment interface{}) (detected bool, err error) {
	defer recoverAttachmentDetection("讨论", &detected, &err)
	root, atts, err := parseAttachmentRoot("讨论", attachment)
	if err != nil {
		return false, err
	}
	for _, a := range atts {
		att, _ := a.(map[string]interface{})
		setStr(&p.AuthEnc, att, "authEnc")
		setStr(&p.OtherInfo, att, "otherInfo")
		setStr(&p.Enc, root, "enc")
		p.IsJob = mapBool(att, "job")
		if att["jobid"] != nil && att["jobid"].(string) == p.JobID {
			return true, nil
		}
	}
	return true, nil
}
