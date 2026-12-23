import { Component } from "react";

// 捕获懒加载页面 chunk 404（如服务端运行期重建前端产物）或模块渲染异常，
// 避免单个页面加载失败导致整个 React 根应用卸载白屏。
export default class RouteErrorBoundary extends Component {
  constructor(props) {
    super(props);
    this.state = { error: null, retryNonce: 0 };
  }

  static getDerivedStateFromError(error) {
    return { error };
  }

  componentDidUpdate(prevProps) {
    if (prevProps.resetKey !== this.props.resetKey && this.state.error) {
      this.setState({ error: null });
    }
  }

  handleRetry = () => {
    this.setState((prev) => ({ error: null, retryNonce: prev.retryNonce + 1 }));
  };

  handleReload = () => {
    window.location.reload();
  };

  render() {
    if (this.state.error) {
      return (
        <div className="card">
          <h3>页面模块加载失败</h3>
          <p className="muted" style={{ marginTop: 8 }}>
            网络异常或前端已发布新版本，导致当前页面资源无法加载。请尝试重试或刷新页面。
          </p>
          <div className="button-row" style={{ marginTop: 14 }}>
            <button type="button" className="btn btn-primary" onClick={this.handleReload}>
              刷新页面
            </button>
            <button type="button" className="btn btn-ghost" onClick={this.handleRetry}>
              重试加载
            </button>
          </div>
        </div>
      );
    }
    return this.props.children;
  }
}
