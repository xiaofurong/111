@echo off
chcp 65001 >nul
echo ==========================================
echo 正在编译调试版 (带黑色控制台窗口)...
echo ==========================================

:: 执行编译命令
go build -o share-sniffer-debug.exe ./launcher/gui

:: 检查编译是否成功
if %errorlevel% neq 0 (
    echo.
    echo [X] 编译失败！请检查上方的错误信息。
    pause
    exit /b %errorlevel%
)

echo.
echo [V] 编译成功！生成文件：share-sniffer-debug.exe
echo.
pause