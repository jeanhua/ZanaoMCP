package zanao

import (
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"sort"
	"strings"
)

// 以下为 App 端请求签名算法（逆向自 APK libAesNew.so 的 JniUtils.makeSign）：
//  1. aB64 = 自定义字母表 Base64(randnum + timestamp)
//  2. key  = md5(aB64)（小写 hex）
//  3. secretRaw[i] = aB64[i] + key[i%32] (mod 256)，secretkey = 标准 Base64(secretRaw)
//  4. 将 TreeMap 中除 "key" 外的字段按 key 字典序拼成 k=v&k=v（包含 randnum__ 与 timestamp__）
//  5. X-Sc-Ah = upper(md5(sig + "&secretkey=" + secretkey))
const (
	stdBase64Alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	appSignAlphabet   = "HySuiITldDszAQ9ZCx2pkePtE0qgUr_JYn1KNjO-afc4b7M658BFGLRVWXhmovw3"
)

func encodeCustomBase64(data []byte, alphabet string) string {
	std := base64.StdEncoding.EncodeToString(data)
	var b strings.Builder
	b.Grow(len(std))
	for i := 0; i < len(std); i++ {
		c := std[i]
		if c == '=' {
			b.WriteByte('=')
			continue
		}
		idx := strings.IndexByte(stdBase64Alphabet, c)
		b.WriteByte(alphabet[idx])
	}
	return b.String()
}

// appMakeSign 计算 App 接口请求头 X-Sc-Ah。
// data 为本次请求的表单字段（键值均为字符串），randnum/timestamp 对应请求头 X-Sc-Nd / X-Sc-Td。
func appMakeSign(data map[string]string, randnum, timestamp string) string {
	m := make(map[string]string, len(data)+2)
	for k, v := range data {
		m[k] = v
	}
	m["timestamp__"] = timestamp
	m["randnum__"] = randnum

	keys := make([]string, 0, len(m))
	for k := range m {
		if k == "key" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var sig strings.Builder
	for _, k := range keys {
		if sig.Len() > 0 {
			sig.WriteByte('&')
		}
		sig.WriteString(k)
		sig.WriteByte('=')
		sig.WriteString(m[k])
	}

	a := encodeCustomBase64([]byte(randnum+timestamp), appSignAlphabet)
	key := md5Hash(a)
	raw := make([]byte, len(a))
	for i := 0; i < len(a); i++ {
		raw[i] = byte((int(a[i]) + int(key[i%len(key)])) & 0xff)
	}
	secretKey := base64.StdEncoding.EncodeToString(raw)

	sum := md5.Sum([]byte(sig.String() + "&secretkey=" + secretKey))
	return strings.ToUpper(hex.EncodeToString(sum[:]))
}
