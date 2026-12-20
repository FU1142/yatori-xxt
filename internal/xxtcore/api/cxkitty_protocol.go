package api

import (
	"fmt"
	"math/rand"
	"net/http"
)

var cxKittyUA = func() string {
	model := fmt.Sprintf("MI%d", rand.Intn(3)+10)
	android := fmt.Sprintf("Android %d", rand.Intn(4)+9)
	return fmt.Sprintf("Dalvik/2.1.0 (Linux; U; %s; %s Build/SKQ1.211006.001) (schild:%s) (device:%s) Language/zh_CN com.chaoxing.mobile/ChaoXingStudy_3_6.3.9_android_phone_10824_250 (@Kalimdor)_%s", android, model, MobileUASign(model, "zh_CN", "6.3.9", "10824_250", IMEI), model, IMEI)
}()

func CxKittyUserAgent() string { return cxKittyUA }

func setCxKittyHeaders(req *http.Request) {
	req.Header.Set("User-Agent", CxKittyUserAgent())
	req.Header.Set("X-Requested-With", "com.chaoxing.mobile")
	req.Header.Set("Accept", "*/*")
}
