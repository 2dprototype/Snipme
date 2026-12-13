@echo off
go build -o Snipme.exe -ldflags "-s -w -H=windowsgui" .
pause
