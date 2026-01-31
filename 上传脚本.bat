@echo off
chcp 65001 >nul
title GitHub 一键上传工具
echo ==========================================
echo      GitHub 一键上传脚本 (自动清理旧关联)
echo ==========================================
echo.

:: 1. 检查是否在 git 项目根目录
if not exist "go.mod" (
    echo [警告] 未检测到 go.mod 文件，请确认你是否在项目根目录下运行此脚本？
    echo.
)

:: 2. 输入仓库地址
set /p REPO_URL="https://github.com/xiaofurong/111.git"

if "%REPO_URL%"=="" (
    echo.
    echo [错误] 地址不能为空！
    pause
    exit /b
)

echo.
echo ------------------------------------------
echo [1/5] 正在初始化...
if not exist .git (
    git init
    echo - 仓库初始化完成
) else (
    echo - 检测到已有 .git，跳过初始化
)

echo.
echo [2/5] 配置远程连接...
:: 强制删除旧的 origin，防止 "remote already exists" 报错
git remote remove origin >nul 2>&1
:: 添加新的 origin
git remote add origin %REPO_URL%
echo - 远程仓库已设置为: %REPO_URL%

echo.
echo [3/5] 添加文件...
git add .

echo.
echo [4/5] 提交代码...
:: 获取当前时间作为提交信息
set cur_time=%date:~0,10% %time:~0,8%
git commit -m "Auto update: %cur_time%"

echo.
echo [5/5] 开始推送 (可能需要你登录 GitHub)...
git branch -M main
git push -u origin main

:: 错误检查
if %errorlevel% neq 0 (
    echo.
    echo ==========================================
    echo [X] 推送失败！
    echo 常见原因：
    echo 1. 网络不通 (请尝试开启或关闭 VPN)
    echo 2. 仓库地址填错
    echo 3. 没有权限 (请在弹出的窗口中登录)
    echo ==========================================
) else (
    echo.
    echo ==========================================
    echo [V] 恭喜！代码已成功上传到 GitHub。
    echo ==========================================
)

pause