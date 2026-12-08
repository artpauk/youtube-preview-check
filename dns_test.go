package main

import "testing"

// buildResponse собирает ответ DNS с одним A-адресом и указателем сжатия на
// имя из вопроса — ровно так отвечает реальный сервер.
func buildResponse(name, ip string) []byte {
	msg := []byte{
		0x12, 0x34, // ID
		0x81, 0x80, // ответ, рекурсия доступна
		0x00, 0x01, // вопросов: 1
		0x00, 0x01, // ответов: 1
		0x00, 0x00, 0x00, 0x00,
	}
	for _, label := range splitLabels(name) {
		msg = append(msg, byte(len(label)))
		msg = append(msg, label...)
	}
	msg = append(msg, 0x00, 0x00, 0x01, 0x00, 0x01) // конец имени, A, IN
	msg = append(msg, 0xC0, 0x0C)                   // имя — указатель на вопрос
	msg = append(msg, 0x00, 0x01, 0x00, 0x01)       // A, IN
	msg = append(msg, 0x00, 0x00, 0x00, 0x3C)       // TTL 60
	msg = append(msg, 0x00, 0x04)                   // длина данных
	msg = append(msg, parseIP(ip)...)
	return msg
}

func splitLabels(name string) []string {
	var out []string
	start := 0
	for i := 0; i <= len(name); i++ {
		if i == len(name) || name[i] == '.' {
			out = append(out, name[start:i])
			start = i + 1
		}
	}
	return out
}

func parseIP(s string) []byte {
	b := make([]byte, 0, 4)
	n := 0
	for i := 0; i <= len(s); i++ {
		if i == len(s) || s[i] == '.' {
			b = append(b, byte(n))
			n = 0
			continue
		}
		n = n*10 + int(s[i]-'0')
	}
	return b
}

func TestParseAnswers(t *testing.T) {
	ips, err := parseAnswers(buildResponse("i.ytimg.com", "173.194.221.198"))
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if len(ips) != 1 || ips[0] != "173.194.221.198" {
		t.Fatalf("получено %v, ожидался один адрес 173.194.221.198", ips)
	}
}

func TestParseAnswersNXDOMAIN(t *testing.T) {
	msg := buildResponse("i.ytimg.com", "0.0.0.0")
	msg[3] = 0x83 // RCODE=3, флаги ответа
	if ips, err := parseAnswers(msg); err != nil || len(ips) != 0 {
		t.Fatalf("NXDOMAIN должен давать пустой список без ошибки, получено %v, %v", ips, err)
	}
}

func TestParseAnswersTruncated(t *testing.T) {
	msg := buildResponse("i.ytimg.com", "173.194.221.198")
	if _, err := parseAnswers(msg[:len(msg)-2]); err == nil {
		t.Fatal("обрезанный ответ должен давать ошибку, а не мусор")
	}
}

func TestBuildQuery(t *testing.T) {
	q, err := buildQuery("i.ytimg.com")
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	// 12 байт заголовка + 1+1 "i" + 1+5 "ytimg" + 1+3 "com" + 1 конец + 4 тип/класс
	if want := 12 + 2 + 6 + 4 + 5; len(q) != want {
		t.Fatalf("длина запроса %d, ожидалась %d", len(q), want)
	}
	if q[12] != 1 || q[13] != 'i' {
		t.Fatalf("запрос начинается не с метки 'i': % x", q[12:15])
	}
}
