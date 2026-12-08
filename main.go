// Command youtube-preview-check проверяет, отдают ли текущие адреса YouTube
// превью и аватарки, и ищет живой адрес, если текущие не работают.
//
// Зачем: провайдер режет пул адресов, на которые DNS указывает для
// i.ytimg.com и yt3.ggpht.com. Сам сайт при этом может открываться, а картинки
// не грузятся. Инструмент спрашивает адреса у роутера, проверяет каждый
// настоящим запросом картинки и говорит, что вписать в конфиг роутера.
package main

import (
	"flag"
	"fmt"
	"os"
	"time"
)

// Возможные исходы проверки.
const (
	verdictOK    = "ok"
	verdictNew   = "new"
	verdictNone  = "none"
	verdictNoDNS = "dns-error"
)

// buildVersion подставляется при сборке: -ldflags "-X main.buildVersion=v0.1.0".
var buildVersion = "dev"

// names — имена, которые браузер спрашивает ради картинок. Проверяем весь
// комплект сразу: обычные превью, i9 (лента) и аватарки.
var names = []string{"i.ytimg.com", "i9.ytimg.com", "yt3.ggpht.com"}

func main() {
	os.Exit(run())
}

func run() int {
	var (
		dnsFlag = flag.String("dns", "", "DNS-сервер для запроса адресов (по умолчанию — шлюз роутера)")
		timeout = flag.Duration("timeout", 7*time.Second, "таймаут одного запроса")
		jsonOut = flag.Bool("json", false, "машинный отчёт в JSON вместо текста")
		outFile = flag.String("out", "", "сохранить отчёт в файл")
		showVer = flag.Bool("version", false, "показать версию и выйти")
	)
	flag.Usage = usage
	flag.Parse()

	if *showVer {
		fmt.Println("youtube-preview-check " + buildVersion)
		return 0
	}
	if flag.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "лишний аргумент: %s\n\n", flag.Arg(0))
		flag.Usage()
		return 2
	}

	enableUTF8Console()
	rep := Report{Version: buildVersion, Time: time.Now()}

	// DNS-сервер: флаг важнее автопоиска. По умолчанию берём шлюз — на домашней
	// сети это и есть роутер, чей конфиг мы в итоге правим.
	server := *dnsFlag
	if server != "" {
		rep.DNS = server
	} else {
		if gw := detectGateway(); gw != "" {
			server = gw
			rep.DNSAuto = true
		} else {
			server = "192.168.1.1"
			rep.DNSNote = "шлюз определить не удалось, взял 192.168.1.1 — если роутер на другом адресе, укажи -dns"
		}
		rep.DNS = server
	}

	rep.Processes, rep.ProcessesKnown = runningTunnels()

	// Спрашиваем адреса именно у роутера: пины ip host живут там, а не в кэше ОС.
	byName := make(map[string][]string, len(names))
	for _, n := range names {
		ips, err := dnsA(server, n, *timeout)
		if err != nil {
			rep.Verdict = verdictNoDNS
			// Полный текст ошибки Go ("read udp 192.168.1.10:65297->...") человеку
			// ничего не даёт, поэтому оставляем только причину.
			rep.Error = fmt.Sprintf("DNS %s не ответил на запрос %s (%s).", server, n, errKind(err))
			emit(&rep, *jsonOut, *outFile)
			return 2
		}
		byName[n] = ips
	}
	rep.DNSAnswers = byName

	// Порядок адресов и имена, которые на них указывают, — как их отдал роутер.
	var ips []string
	namesByIP := make(map[string][]string, len(ips))
	for _, n := range names {
		for _, ip := range byName[n] {
			if _, seen := namesByIP[ip]; !seen {
				ips = append(ips, ip)
			}
			if !containsString(namesByIP[ip], n) {
				namesByIP[ip] = append(namesByIP[ip], n)
			}
		}
	}

	rep.Current = probeAll(ips, *timeout, 4)
	for i := range rep.Current {
		rep.Current[i].Names = namesByIP[rep.Current[i].IP]
		rep.Current[i].From = "DNS роутера"
	}

	var alive []string
	for _, r := range rep.Current {
		if r.OK {
			alive = append(alive, r.IP)
			continue
		}
		// Мёртвая запись, которую роутер всё ещё отдаёт, — её и предлагаем убрать.
		for _, n := range r.Names {
			rep.Dead = append(rep.Dead, Dead{Name: n, IP: r.IP})
		}
	}

	// Живой адрес, который обслуживает все три имени сразу: только он годится
	// как замена, иначе одно из имён останется с дырой.
	best := ""
	for _, ip := range alive {
		if len(namesByIP[ip]) == len(names) {
			best = ip
			break
		}
	}

	if best != "" {
		rep.Verdict = verdictOK
		rep.Best = best
		b := burstProbe(best, *timeout)
		rep.Burst = &b
		emit(&rep, *jsonOut, *outFile)
		return 0
	}

	// Текущие адреса мертвы — ищем живые среди ответов сторонних DNS и запасного
	// списка. Роутер их не отдаст: там сидят только наши пины.
	cand := candidates(byName)
	ips = ips[:0]
	from := make(map[string]string, len(cand))
	for ip := range cand {
		ips = append(ips, ip)
	}
	sortStrings(ips)
	for ip := range cand {
		from[ip] = cand[ip]
	}
	rep.Checked = len(ips)
	results := probeAll(ips, *timeout, 8)
	var live []Result
	for _, r := range results {
		r.From = from[r.IP]
		if r.OK {
			live = append(live, r)
		}
	}
	sortByMs(live)
	rep.Candidates = live

	if len(live) == 0 {
		rep.Verdict = verdictNone
		emit(&rep, *jsonOut, *outFile)
		return 1
	}

	rep.Verdict = verdictNew
	rep.Best = live[0].IP
	b := burstProbe(rep.Best, *timeout)
	rep.Burst = &b
	emit(&rep, *jsonOut, *outFile)
	return 3
}

func usage() {
	out := flag.CommandLine.Output()
	fmt.Fprintf(out, `youtube-preview-check %s — проверяет, отдают ли адреса YouTube превью.

Запуск:            youtube-preview-check
Свой DNS-сервер:   youtube-preview-check -dns 192.168.1.1
Машинный отчёт:    youtube-preview-check -json > report.json
Сохранить отчёт:   youtube-preview-check -out previews-report.txt

Коды возврата:
  0 — текущие адреса работают
  1 — живых адресов не найдено
  2 — DNS-сервер не ответил (сеть или адрес неверный)
  3 — найден рабочий адрес, нужно поправить роутер

Флаги:
`, buildVersion)
	flag.PrintDefaults()
}
