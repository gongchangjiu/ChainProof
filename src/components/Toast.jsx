import Icon from "./Icon";

const ICONS = {
  success: "check",
  error: "alert",
  warning: "alert",
  info: "clock"
};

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
