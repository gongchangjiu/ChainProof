import { useEffect, useState } from "react";
import Icon from "./Icon";

const ICONS = {
  success: "check",
  error: "alert",
  warning: "alert",
  info: "clock"
};

let currentToast = null;
let dismissTimer = null;
const listeners = new Set();

function emitToast() {
  for (const listener of listeners) {
    listener(currentToast);
  }
}

export function pushToast(message, type = "success") {
  if (dismissTimer) {
    clearTimeout(dismissTimer);
    dismissTimer = null;
  }
  currentToast = { message, type, id: Date.now() };
  emitToast();
  dismissTimer = setTimeout(() => {
    currentToast = null;
    dismissTimer = null;
    emitToast();
  }, 5200);
}

export function clearToast() {
  if (dismissTimer) {
    clearTimeout(dismissTimer);
    dismissTimer = null;
  }
  if (!currentToast) return;
  currentToast = null;
  emitToast();
}

export function ToastHost() {
  const [toast, setToast] = useState(() => currentToast);

  useEffect(() => {
    listeners.add(setToast);
    setToast(currentToast);
    return () => {
      listeners.delete(setToast);
    };
  }, []);

  return <Toast toast={toast} onClose={clearToast} />;
}

export default function Toast({ toast, onClose }) {
  if (!toast) return null;

  return (
    <div className={`toast toast-${toast.type || "info"}`} role="status">
      <span className="toast-icon">
        <Icon name={ICONS[toast.type] || "clock"} size={18} />
      </span>
      <span className="toast-message">{toast.message}</span>
      <button type="button" className="toast-close" onClick={onClose} aria-label="关闭提示">
        <Icon name="x" size={14} />
      </button>
    </div>
  );
}
