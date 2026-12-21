import React from "react";
import ReactDOM from "react-dom/client";
import App from "./App.jsx";
import "./styles.css";

// crypto.subtle 只在安全上下文（https 或 localhost）可用；局域网 IP 访问时先给出明确提示。
const localHosts = ["localhost", "127.0.0.1", "::1"];
if (!window.isSecureContext && !localHosts.includes(window.location.hostname)) {
  const banner = document.createElement("div");
  banner.className = "insecure-banner";
  banner.textContent =
    "当前通过局域网地址访问，浏览器不提供 crypto.subtle：文件哈希无法计算，链上数据也无法读取。请改用本机安全上下文 http://127.0.0.1:18080（或启动器实际显示的后端端口）打开。";
  document.body.prepend(banner);
}

ReactDOM.createRoot(document.getElementById("root")).render(
  <React.StrictMode>
    <App />
  </React.StrictMode>
);
