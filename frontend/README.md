# Sovereign Frontend

Vite 8 + React Router v7 前端，使用 Tailwind CSS 和 shadcn/ui 构建。

## 开发

```bash
npm install
npm run dev
```

访问 `http://localhost:5173` 查看结果。开发服务器仅代理 `/api`、`/extc2`、`/ws` 到无头 Teamserver `127.0.0.1:8000`；桌面端连接管理页是唯一的登录入口，Teamserver 不再托管前端页面。

## 构建

```bash
npm run build
```

输出目录: `out/`（供 Windows 桌面端嵌入；`scripts/build-desktop.ps1` 会同步到 `desktop/frontend_dist/`）

## 技术栈

- Vite 8 + React Router v7 (BrowserRouter)
- React 19
- TypeScript 5
- Tailwind CSS 4 (PostCSS)
- shadcn/ui (base-nova, `@base-ui/react`)

## 项目结构

```
src/main.tsx       — 入口，挂载 RouterProvider
src/router.tsx     — 路由表（52 条主路由，页面级 React.lazy 分包）
src/pages/         — 页面（按路由分目录，页面私有逻辑放同目录 components/）
src/components/    — React 组件
src/components/ui/ — shadcn/ui 原语
src/lib/           — 工具函数、API 客户端、i18n、hooks
src/styles/        — globals.css（Tailwind 4 入口与设计 token）
src/types/         — TypeScript 类型定义
```

## 关键特性

- 纯 SPA，仅由 Windows Wails 桌面客户端嵌入（`desktop/frontend_dist/`）；Teamserver 不提供 HTML 页面
- 连接管理（`/connect`）负责选择 Teamserver、TLS 指纹校验与登录
- 暗色模式 (`.dark` class on `<html>`)
- 国际化 (`useI18n()` hook)
- WebSocket 实时更新

## 禁止模式

- 使用 CDN 版 Tailwind (`public/js/tailwind.min.js`)
- `@tailwind base;` / `@tailwind components;` / `@tailwind utilities;`
- 重新引入 Next.js 运行时或 `next/*` shim（项目已完全迁到 Vite）
