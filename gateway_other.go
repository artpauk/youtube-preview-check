//go:build !windows && !linux && !darwin

package main

// На остальных системах шлюз не определяем: пустая строка заставит main взять
// адрес по умолчанию и подсказать пользователю флаг -dns.
func detectGateway() string { return "" }
