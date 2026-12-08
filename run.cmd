@echo off
rem Запуск проверки двойным щелчком: окно не закроется, пока не нажмёшь Enter.
rem Флаги прокидываются дальше: run.cmd -dns 192.168.1.1
cd /d "%~dp0"
youtube-preview-check.exe %*
if "%~1"=="" pause
