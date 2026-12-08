package main

import (
	"bufio"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"time"
)

const (
	// Превью реального видео — по нему и проверяем, что адрес отдаёт картинки.
	previewHost = "i.ytimg.com"
	previewPath = "/vi/dQw4w9WgXcQ/hqdefault.jpg"
	// Аватарка: путь заведомо несуществующий, поэтому 400/404 — тоже норма.
	// Важно, что сервер ответил, а не оборвал TLS.
	avatarHost = "yt3.ggpht.com"
	avatarPath = "/ytc/probe=s176-c-k-c0x00ffffff-no-rj"
	// Некоторые фронтенды отдают обычные превью, но не отдают i9 — проверяем
	// отдельно, чтобы не предложить для пина адрес с дырой.
	preview9Host = "i9.ytimg.com"
	preview9Path = "/vi/9bZkp7q19f0/mqdefault.jpg"

	maxBody = 2 << 20
)

// probeIP проверяет адрес тремя запросами: превью, аватарка и i9.
func probeIP(ip string, timeout time.Duration) Result {
	res := Result{IP: ip}
	start := time.Now()

	status, size, err := fetch(ip, previewHost, previewPath, timeout)
	res.Ms = time.Since(start).Milliseconds()
	if err != nil {
		res.Note = "нет связи (" + errKind(err) + ")"
		return res
	}
	if status != http.StatusOK || size < 1000 {
		res.Note = fmt.Sprintf("превью: HTTP %d", status)
		return res
	}

	// Сертификат и HTTP работают; аватарка проверяется отдельно, её ответ
	// любого кода считается нормой.
	if _, _, err := fetch(ip, avatarHost, avatarPath, timeout); err != nil {
		res.Note = "аватарка: " + errKind(err)
		return res
	}

	status, size, err = fetch(ip, preview9Host, preview9Path, timeout)
	if err != nil {
		res.Note = "i9: " + errKind(err)
		return res
	}
	if status != http.StatusOK || size < 1000 {
		res.Note = fmt.Sprintf("i9: HTTP %d", status)
		return res
	}

	res.OK = true
	res.Note = fmt.Sprintf("превью %d б, аватарка и i9 ок", size)
	return res
}

// fetch делает TLS-соединение с проверкой сертификата и один GET поверх него.
// HTTP-клиент Go здесь не подходит: он пойдёт по DNS, а нам нужен конкретный IP.
func fetch(ip, host, path string, timeout time.Duration) (int, int64, error) {
	dialer := &net.Dialer{Timeout: timeout}
	// NextProtos обязателен: без него Go поторгуется за h2 и рукопожатие пройдёт,
	// а сырой HTTP/1.1 запрос сервер не поймёт.
	conn, err := tls.DialWithDialer(dialer, "tcp", net.JoinHostPort(ip, "443"), &tls.Config{
		ServerName: host,
		MinVersion: tls.VersionTLS12,
		NextProtos: []string{"http/1.1"},
	})
	if err != nil {
		return 0, 0, err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(timeout))

	req := fmt.Sprintf("GET %s HTTP/1.1\r\nHost: %s\r\nUser-Agent: Mozilla/5.0\r\n"+
		"Accept: image/avif,image/webp,image/*,*/*\r\nConnection: close\r\n\r\n", path, host)
	if _, err := conn.Write([]byte(req)); err != nil {
		return 0, 0, err
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		return 0, 0, err
	}
	defer resp.Body.Close()
	n, _ := io.Copy(io.Discard, io.LimitReader(resp.Body, maxBody))
	return resp.StatusCode, n, nil
}

// probeAll проверяет адреса параллельно, сохраняя порядок входа — так отчёт
// читается в том же порядке, в котором роутер отдал записи.
func probeAll(ips []string, timeout time.Duration, workers int) []Result {
	res := make([]Result, len(ips))
	sem := make(chan struct{}, workers)
	var wg sync.WaitGroup
	for i, ip := range ips {
		wg.Add(1)
		go func(i int, ip string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			res[i] = probeIP(ip, timeout)
		}(i, ip)
	}
	wg.Wait()
	return res
}

// burstIDs — 24 реальных видео: столько превью грузит одна страница выдачи.
var burstIDs = []string{
	"dQw4w9WgXcQ", "9bZkp7q19f0", "kJQP7kiw5Fk", "JGwWNGJdvx8", "RgKAFK5djSk",
	"OPf0YbXqDm0", "fJ9rUzIMcZQ", "CevxZvSJLk8", "hT_nvWreIhg", "YQHsXMglC9A",
	"60ItHLz5WEA", "6Ejga4kJUts", "papuvlVeZg8", "09R8_2nJtjg", "QcIy9NiNbmo",
	"7wtfhZwyrcc", "3AtDnEC4zak", "ktvTqknDobU", "uelHwf8o7_U", "nfs8NYg7yQM",
	"5qap5aO4i9A", "8UVNT4wvIGY", "rYEDA3JcQqw", "dQw4w9WgXcQ",
}

// burstProbe повторяет то, что делает настоящая страница: тянет все превью
// разом. Один удачный запрос ещё не значит, что адрес выдержит нагрузку.
func burstProbe(ip string, timeout time.Duration) Burst {
	start := time.Now()
	sem := make(chan struct{}, 12)
	var (
		wg sync.WaitGroup
		mu sync.Mutex
		ok int
	)
	for _, id := range burstIDs {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			status, size, err := fetch(ip, previewHost, "/vi/"+id+"/hqdefault.jpg", timeout)
			if err == nil && status == http.StatusOK && size > 1000 {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}(id)
	}
	wg.Wait()
	return Burst{OK: ok, Total: len(burstIDs), Seconds: time.Since(start).Seconds()}
}

// errKind — короткая причина для отчёта: полный текст ошибки Go в таблицу не
// влезает и человеку ничего не объясняет.
func errKind(err error) string {
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return "таймаут"
	}
	var certErr *tls.CertificateVerificationError
	if errors.As(err, &certErr) || errors.Is(err, &tls.RecordHeaderError{}) {
		return "сертификат"
	}
	s := err.Error()
	switch {
	case containsAny(s, "connection reset", "broken pipe"):
		return "сброс"
	case containsAny(s, "EOF", "unexpected"):
		return "обрыв"
	case containsAny(s, "no route", "network is unreachable", "connection refused"):
		return "нет маршрута"
	}
	return "ошибка"
}
