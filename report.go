package main

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
)

// Result — итог проверки одного адреса.
type Result struct {
	IP    string   `json:"ip"`
	OK    bool     `json:"ok"`
	Note  string   `json:"note"`
	Ms    int64    `json:"ms"`
	Names []string `json:"names,omitempty"`
	From  string   `json:"from,omitempty"`
}

// Dead — запись из DNS роутера, которая не отдала картинку.
type Dead struct {
	Name string `json:"name"`
	IP   string `json:"ip"`
}

type Burst struct {
	OK      int     `json:"ok"`
	Total   int     `json:"total"`
	Seconds float64 `json:"seconds"`
}

// Report — всё, что инструмент узнал за один запуск. Он же уходит в JSON,
// чтобы человек мог приложить машинный отчёт к issue вместо скриншота.
type Report struct {
	Version        string              `json:"version"`
	Time           time.Time           `json:"time"`
	DNS            string              `json:"dns"`
	DNSAuto        bool                `json:"dns_auto"`
	DNSNote        string              `json:"dns_note,omitempty"`
	DNSAnswers     map[string][]string `json:"dns_answers"`
	Processes      []string            `json:"processes"`
	ProcessesKnown bool                `json:"processes_known"`
	Current        []Result            `json:"current"`
	Candidates     []Result            `json:"candidates,omitempty"`
	Checked        int                 `json:"checked"`
	Dead           []Dead              `json:"dead,omitempty"`
	Verdict        string              `json:"verdict"`
	Best           string              `json:"best,omitempty"`
	Burst          *Burst              `json:"burst,omitempty"`
	Error          string              `json:"error,omitempty"`
}

// emit печатает отчёт в выбранном виде и, если попросили, кладёт его в файл.
func emit(r *Report, asJSON bool, outPath string) {
	text := renderText(r)
	if asJSON {
		data, err := json.MarshalIndent(r, "", "  ")
		if err != nil {
			fmt.Fprintln(os.Stderr, "не удалось собрать JSON:", err)
			return
		}
		text = string(data) + "\n"
	}
	fmt.Print(text)

	if outPath == "" {
		return
	}
	if err := os.WriteFile(outPath, []byte(text), 0o644); err != nil {
		// Отчёт уже напечатан, так что это предупреждение, а не провал проверки.
		fmt.Fprintln(os.Stderr, "не удалось записать отчёт:", err)
		return
	}
	fmt.Fprintln(os.Stderr, "Отчёт: "+outPath)
}

func renderText(r *Report) string {
	var b strings.Builder
	w := func(format string, a ...any) { fmt.Fprintf(&b, format+"\n", a...) }

	w("Проверка превью YouTube — %s", r.Time.Format("02.01.2006 15:04"))
	if r.Version != "" && r.Version != "dev" {
		w("Версия: %s", r.Version)
	}
	w("%s", strings.Repeat("=", 62))

	switch {
	case r.ProcessesKnown && len(r.Processes) > 0:
		w("Обход: запущен (%s).", strings.Join(r.Processes, ", "))
	case r.ProcessesKnown:
		w("Обход: winws2/nfqws2 в списке процессов не видно.")
	default:
		w("Обход: список процессов посмотреть не удалось — смотри результат ниже.")
	}
	if r.DNSAuto {
		w("DNS: %s (шлюз определён автоматически)", r.DNS)
	} else {
		w("DNS: %s", r.DNS)
	}
	if r.DNSNote != "" {
		w("%s", r.DNSNote)
	}
	w("")

	if r.Verdict == verdictNoDNS {
		w("%s", r.Error)
		w("")
		w("Проверь, что компьютер в сети роутера; если адрес другой — укажи его: -dns 192.168.1.1")
		return b.String()
	}

	w("DNS %s говорит:", r.DNS)
	for _, n := range names {
		if ips := r.DNSAnswers[n]; len(ips) > 0 {
			w("  %-14s %s", n, strings.Join(ips, ", "))
		} else {
			w("  %-14s <пусто>", n)
		}
	}
	w("")

	if len(r.Current) > 0 {
		w("Проверка текущих адресов:")
		for _, c := range r.Current {
			state := "НЕТ"
			if c.OK {
				state = "ok"
			}
			w("  %-16s %-4s %-34s %5d мс  (%s)", c.IP, state, c.Note, c.Ms, strings.Join(c.Names, ", "))
		}
		w("")
	}

	switch r.Verdict {
	case verdictOK:
		w("ИТОГ: текущие адреса работают, менять ничего не нужно.")
		if r.Burst != nil {
			w("Нагрузка: %d/%d превью параллельно за %.1f с", r.Burst.OK, r.Burst.Total, r.Burst.Seconds)
		}
		if dead := uniqueDeadNames(r.Dead); len(dead) > 0 {
			w("")
			w("Лишние нерабочие записи в DNS роутера: картинки не ломают, но копить их незачем —")
			w("клиент перебирает мёртвые адреса. Убрать, по строке:")
			for _, n := range dead {
				w("  no ip host %s", n)
			}
			w("  system configuration save")
		}

	case verdictNew:
		w("Текущие адреса не отдают картинки. Ищу живые фронтенды...")
		w("")
		w("Найдены рабочие адреса (в порядке скорости):")
		limit := len(r.Candidates)
		if limit > 5 {
			limit = 5
		}
		for _, c := range r.Candidates[:limit] {
			w("  %-16s %5d мс  %-30s (%s)", c.IP, c.Ms, c.Note, c.From)
		}
		if r.Burst != nil {
			w("Нагрузка на %s: %d/%d превью параллельно за %.1f с", r.Best, r.Burst.OK, r.Burst.Total, r.Burst.Seconds)
		}
		w("")
		w("Вставь в консоль роутера Keenetic (NDMS), по строке:")
		for _, n := range names {
			w("  ip host %s %s", n, r.Best)
		}
		w("  system configuration save")
		if dead := uniqueDeadNames(r.Dead); len(dead) > 0 {
			w("")
			w("Старые нерабочие записи — удалить ПОСЛЕ того, как вставлен новый адрес,")
			w("иначе превью пропадут до сохранения:")
			for _, n := range dead {
				w("  no ip host %s", n)
			}
			w("  system configuration save")
		}
		w("")
		w("Дальше заставь браузер забыть старые адреса:")
		w("  1. ipconfig /flushdns (Linux: resolvectl flush-caches, macOS: dscacheutil -flushcache)")
		w("  2. Chrome/Edge: chrome://net-internals/#dns → Clear host cache")
		w("  3. закрыть браузер целиком и открыть заново")
		w("  4. повтори проверку — должно быть «текущие адреса работают»")

	default: // verdictNone
		w("ИТОГ: живых адресов не найдено — менять пока нечего.")
		w("Проверено адресов: %d.", r.Checked)
		if !r.ProcessesKnown || len(r.Processes) == 0 {
			w("Похоже, обход не запущен — включи его и повтори проверку.")
		}
		w("Если обход работает и адресов всё равно нет: провайдер режет шире обычного,")
		w("и запасные адреса придётся искать вручную.")
	}
	return b.String()
}

// uniqueDeadNames — имена из мёртвых записей без повторов: NDMS удаляет запись
// по имени целиком, поэтому `no ip host i.ytimg.com` повторов не требует.
func uniqueDeadNames(dead []Dead) []string {
	sorted := append([]Dead(nil), dead...)
	sort.SliceStable(sorted, func(i, j int) bool {
		ni, nj := nameIndex(sorted[i].Name), nameIndex(sorted[j].Name)
		if ni != nj {
			return ni < nj
		}
		return sorted[i].IP < sorted[j].IP
	})
	var out []string
	for _, d := range sorted {
		if !containsString(out, d.Name) {
			out = append(out, d.Name)
		}
	}
	return out
}

func nameIndex(name string) int {
	for i, n := range names {
		if n == name {
			return i
		}
	}
	return len(names)
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func dedupe(in []string) []string {
	if len(in) < 2 {
		return in
	}
	out := in[:1]
	for _, v := range in[1:] {
		if v != out[len(out)-1] {
			out = append(out, v)
		}
	}
	return out
}

// sortStrings и sortByMs — тонкие обёртки, чтобы main не тянул sort ради двух
// вызовов и не путался в замыканиях при чтении.
func sortStrings(in []string) { sort.Strings(in) }

func sortByMs(in []Result) {
	sort.SliceStable(in, func(i, j int) bool { return in[i].Ms < in[j].Ms })
}
