@echo off
cd /d "%~dp0"
echo 正在启动 ShareSniffer...

:: 必须开启 CGO 才能支持 SQLite 数据库
set CGO_ENABLED=1

:: 运行 GUI 入口文件
go run launcher/gui/main.go

if %errorlevel% neq 0 (
    echo.
    echo [错误] 启动失败，请检查报错信息
    pause
)