# BENZHI_README

## 项目说明
- 项目：benzhi-project-2d9029d2-87de-4077-a5e7-ac82f554ae93
- 项目用途：已完整实现实验室能力验证偏差闭环工作台，包含冻结基线、盲样结果判定、偏差确认、根因与纠正措施、证据核验、复测独立复核、关闭归档、并发修订控制、请求幂等、可恢复审计存储和响应式浏览器界面。
- Go 工具链：`golang:1.23`
- 前端工具链：原生 HTML、CSS 和 JavaScript，由 Go 服务直接提供

## 项目描述
- 项目名称：实验室能力验证偏差闭环工作台
- 项目介绍：面向检测实验室质量负责人和技术审核员的浏览器工作台，用一条完整流程管理能力验证轮次中的盲样结果、偏差确认、根因分析、纠正措施、复测复核与关闭归档。Go 服务提供原生 HTML、CSS、JavaScript 和同源 JSON 接口，所有关键状态变化均受修订号并发控制并形成可恢复审计记录。
- 项目概述：面向检测实验室质量负责人和技术审核员的浏览器工作台，用一条完整流程管理能力验证轮次中的盲样结果、偏差确认、根因分析、纠正措施、复测复核与关闭归档。Go 服务提供原生 HTML、CSS、JavaScript 和同源 JSON 接口，所有关键状态变化均受修订号并发控制并形成可恢复审计记录。
- 核心工作流：质量负责人建立能力验证轮次并登记盲样要求，检测人员提交结果后由系统判定并确认偏差；责任人完成根因分析、制定和执行纠正措施，技术审核员核验复测结果，最终关闭轮次并封存审计摘要。
- 对外接口：Go 服务提供可在浏览器完成全流程的原生能力验证工作台，并以同源 JSON 接口驱动页面；监听地址支持 -addr=127.0.0.1:<port>，也支持通过 PORT 绑定 127.0.0.1:<PORT>，默认使用 127.0.0.1:19081，绝不默认绑定 0.0.0.0 或常见低位端口。

## 标准构建、运行和测试命令
进入容器后执行：
cd '/app' && GOTOOLCHAIN=local go build ./...

cd /app && GOTOOLCHAIN=local go run ./cmd/server -addr=127.0.0.1:19081 -selfcheck

cd '/app' && GOTOOLCHAIN=local go test ./...

## Docker 构建和进入容器
chmod +x build_benzhi_docker.sh

./build_benzhi_docker.sh benzhi-project-2d9029d2-87de-4077-a5e7-ac82f554ae93-amd64 linux/amd64

./build_benzhi_docker.sh benzhi-project-2d9029d2-87de-4077-a5e7-ac82f554ae93-arm64 linux/arm64

docker run -it benzhi-project-2d9029d2-87de-4077-a5e7-ac82f554ae93-amd64:latest

## 题目验证命令
1. 预期退出码 0：`go test ./...`
2. 预期退出码 0：`go run ./cmd/server -addr=127.0.0.1:19081 -selfcheck`
