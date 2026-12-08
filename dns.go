package main

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"net"
	"net/http"
	"sort"
	"strings"
	"time"
)

// curated — фронтенды, которые уже отдавали картинки в декабре 2026. Часть из
// них наверняка умрёт, но как кандидаты они лишними не бывают.
var curated = []string{
	"173.194.221.198", "173.194.73.198", "142.251.155.4", "64.233.164.198",
	"142.251.155.13", "142.251.150.13", "209.85.233.198", "74.125.131.198",
}

// dnsA спрашивает A-записи напрямую у указанного сервера по UDP.
//
// Резолвер из net здесь не годится: он сначала смотрит в файл hosts, а нам
// нужен именно ответ роутера — там сидят пины `ip host`, из-за которых
// картинки и не грузятся. Поэтому пакет собираем руками.
func dnsA(server, name string, timeout time.Duration) ([]string, error) {
	query, err := buildQuery(name)
	if err != nil {
		return nil, err
	}
	conn, err := net.DialTimeout("udp", net.JoinHostPort(server, "53"), timeout)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(timeout))

	if _, err := conn.Write(query); err != nil {
		return nil, err
	}
	buf := make([]byte, 4096)
	n, err := conn.Read(buf)
	if err != nil {
		return nil, err
	}
	return parseAnswers(buf[:n])
}

func buildQuery(name string) ([]byte, error) {
	b := make([]byte, 12, 64)
	binary.BigEndian.PutUint16(b[0:2], uint16(rand.Intn(65536)))
	binary.BigEndian.PutUint16(b[2:4], 0x0100) // RD: рекурсивный запрос
	binary.BigEndian.PutUint16(b[4:6], 1)      // один вопрос
	for _, label := range strings.Split(name, ".") {
		if len(label) == 0 || len(label) > 63 {
			return nil, fmt.Errorf("непригодное имя %q", name)
		}
		b = append(b, byte(len(label)))
		b = append(b, label...)
	}
	b = append(b, 0, 0, 1, 0, 1) // конец имени, QTYPE=A, QCLASS=IN
	return b, nil
}

func parseAnswers(msg []byte) ([]string, error) {
	if len(msg) < 12 {
		return nil, errors.New("короткий ответ DNS")
	}
	if rcode := msg[3] & 0x0F; rcode != 0 {
		switch rcode {
		case 2:
			return nil, errors.New("DNS ответил SERVFAIL")
		case 3:
			return nil, nil // NXDOMAIN — записей просто нет
		case 5:
			return nil, errors.New("DNS отказал в запросе (REFUSED)")
		default:
			return nil, fmt.Errorf("DNS вернул код ошибки %d", rcode)
		}
	}
	qd := int(binary.BigEndian.Uint16(msg[4:6]))
	an := int(binary.BigEndian.Uint16(msg[6:8]))

	pos := 12
	for i := 0; i < qd; i++ {
		p, err := skipName(msg, pos)
		if err != nil {
			return nil, err
		}
		pos = p + 4 // QTYPE + QCLASS
	}

	var out []string
	for i := 0; i < an; i++ {
		p, err := skipName(msg, pos)
		if err != nil {
			return nil, err
		}
		if p+10 > len(msg) {
			return nil, errors.New("обрезанный ответ DNS")
		}
		rtype := binary.BigEndian.Uint16(msg[p : p+2])
		rdlen := int(binary.BigEndian.Uint16(msg[p+8 : p+10]))
		data := msg[p+10:]
		if len(data) < rdlen {
			return nil, errors.New("обрезанный ответ DNS")
		}
		// Нас интересуют только A: CNAME-цепочку сервер обычно уже развернул.
		if rtype == 1 && rdlen == 4 {
			out = append(out, net.IP(data[:4]).String())
		}
		pos = p + 10 + rdlen
	}
	sort.Strings(out)
	return dedupe(out), nil
}

// skipName возвращает позицию сразу после имени (учитывая сжатие ответа).
func skipName(msg []byte, pos int) (int, error) {
	for {
		if pos >= len(msg) {
			return 0, errors.New("обрезанный ответ DNS")
		}
		l := int(msg[pos])
		switch {
		case l == 0:
			return pos + 1, nil
		case l&0xC0 == 0xC0: // указатель на другое имя
			if pos+2 > len(msg) {
				return 0, errors.New("обрезанный ответ DNS")
			}
			return pos + 2, nil
		default:
			pos += l + 1
		}
	}
}

type dohEndpoint struct {
	label string
	url   string
	extra map[string]string
}

// Сторонние резолверы по HTTPS: провайдер их не подменяет, поэтому они дают
// альтернативные пулы, когда роутер отдаёт только мёртвые пины.
var dohEndpoints = []dohEndpoint{
	{label: "dns.google", url: "https://dns.google/resolve?name=%s&type=A"},
	{label: "cloudflare", url: "https://cloudflare-dns.com/dns-query?name=%s&type=A",
		extra: map[string]string{"accept": "application/dns-json"}},
}

func dohLookup(client *http.Client, name string) map[string]string {
	out := make(map[string]string)
	for _, ep := range dohEndpoints {
		req, err := http.NewRequest("GET", fmt.Sprintf(ep.url, name), nil)
		if err != nil {
			continue
		}
		for k, v := range ep.extra {
			req.Header.Set(k, v)
		}
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		var payload struct {
			Answer []struct {
				Type int    `json:"type"`
				Data string `json:"data"`
			} `json:"Answer"`
		}
		err = json.NewDecoder(resp.Body).Decode(&payload)
		resp.Body.Close()
		if err != nil {
			continue
		}
		for _, a := range payload.Answer {
			if a.Type == 1 && net.ParseIP(a.Data) != nil {
				out[a.Data] = ep.label
			}
		}
	}
	return out
}

// candidates собирает все адреса, которые стоит проверить: то, что отдаёт
// роутер, ответы сторонних DNS и запасной список. Источник подписываем, чтобы
// в отчёте было видно, откуда адрес взялся.
func candidates(byName map[string][]string) map[string]string {
	out := make(map[string]string)
	for _, ips := range byName {
		for _, ip := range ips {
			out[ip] = "DNS роутера"
		}
	}
	client := &http.Client{Timeout: 6 * time.Second}
	for _, n := range []string{"i.ytimg.com", "yt3.ggpht.com"} {
		for ip, label := range dohLookup(client, n) {
			if _, ok := out[ip]; !ok {
				out[ip] = "DoH " + label
			}
		}
	}
	for _, ip := range curated {
		if _, ok := out[ip]; !ok {
			out[ip] = "запасной список"
		}
	}
	return out
}
