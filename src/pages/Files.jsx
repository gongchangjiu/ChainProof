import { useEffect, useState } from "react";
import Icon from "../components/Icon";
import { Badge, CopyButton, EmptyState, Spinner } from "../components/ui";
import { deleteServerFile, downloadServerFile, fetchFiles } from "../lib/api";
import { formatBytes, shortHash } from "../lib/format";

function formatFileTime(value) {
  if (!value) return "—";
  return new Date(value).toLocaleString("zh-CN", {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    hour12: false
  });
}

export default function Files({ wallet, roles, notify }) {
  const [files, setFiles] = useState([]);
  const [currentUser, setCurrentUser] = useState(null);
  const [page, setPage] = useState(1);
  const [pageSize] = useState(20);
  const [total, setTotal] = useState(0);
  const [keyword, setKeyword] = useState("");
  const [input, setInput] = useState("");
  const [loading, setLoading] = useState(false);
  const [workingId, setWorkingId] = useState(null);
  const [error, setError] = useState("");
  const [refreshTick, setRefreshTick] = useState(0);

  useEffect(() => {
    let cancelled = false;

    async function load() {
      if (!wallet) {
        setFiles([]);
        setTotal(0);
        setCurrentUser(null);
        return;
      }

      setLoading(true);
      setError("");
      try {
        const data = await fetchFiles(wallet, { page, pageSize, keyword });
        if (cancelled) return;
        setFiles(Array.isArray(data?.items) ? data.items : []);
        setTotal(Number(data?.total) || 0);
        setCurrentUser(data?.currentUser || null);
      } catch (loadError) {
        if (cancelled) return;
        setError(loadError?.message || "读取文件列表失败");
      } finally {
        if (!cancelled) setLoading(false);
      }
    }

    load();
    return () => {
      cancelled = true;
    };
  }, [wallet, page, pageSize, keyword, refreshTick]);

  async function handleDownload(file) {
    setWorkingId(file.id);
    try {
      const { blob, filename } = await downloadServerFile(wallet, file.id);
      const url = URL.createObjectURL(blob);
      const link = document.createElement("a");
      link.href = url;
      link.download = filename || file.fileName;
      link.click();
      URL.revokeObjectURL(url);
    } catch (downloadError) {
      notify(downloadError?.message || "下载失败", "error");
    } finally {
      setWorkingId(null);
    }
  }

  async function handleDelete(file) {
    if (!window.confirm(`确定删除“${file.fileName}”吗？关联的链上提交记录不会删除，只会解除文件引用。`)) {
      return;
    }

    setWorkingId(file.id);
    try {
      await deleteServerFile(wallet, file.id);
      notify("文件已删除", "success");
      setRefreshTick((tick) => tick + 1);
    } catch (deleteError) {
      notify(deleteError?.message || "删除失败", "error");
    } finally {
      setWorkingId(null);
    }
  }

  if (!wallet) {
    return (
      <div className="card">
        <EmptyState
          icon="folder"
          title="连接钱包后查看归档文件"
          description="文件归档需要后端登录。连接钱包后会自动签名登录，研究者只能看到自己的文件，项目负责人可以查看全部。"
        />
      </div>
    );
  }

  const canDelete = (file) =>
    roles?.teacher || currentUser?.role === "admin" || file.ownerId === currentUser?.id;

  const totalPages = Math.max(1, Math.ceil(total / pageSize));

  return (
    <div className="page-stack">
      <div className="card">
        <div className="records-toolbar">
          <form
            className="search-box"
            onSubmit={(event) => {
              event.preventDefault();
              setKeyword(input.trim());
              setPage(1);
            }}
          >
            <Icon name="search" size={17} />
            <input
              value={input}
              onChange={(event) => setInput(event.target.value)}
              placeholder="搜索文件名或 SHA-256"
            />
          </form>

          <button
            type="button"
            className="btn btn-ghost"
            onClick={() => {
              setInput("");
              setKeyword("");
              setPage(1);
            }}
          >
            清除搜索
          </button>

          <button
            type="button"
            className="btn btn-ghost"
            onClick={() => setRefreshTick((tick) => tick + 1)}
            disabled={loading}
          >
            <Icon name="refresh" size={16} />
            刷新
          </button>
        </div>

        <div className="records-summary">
          <span>
            共 <strong>{total}</strong> 个归档文件，当前第 {page}/{totalPages} 页
          </span>
          <span className="mono muted">
            {roles?.teacher || currentUser?.role === "admin" ? "项目负责人视图 · 全部文件" : "仅显示本人文件"}
          </span>
        </div>

        {loading ? (
          <div className="inline-loading">
            <Spinner /> 正在读取文件…
          </div>
        ) : error ? (
          <div className="alert alert-error">
            <div>
              <strong>读取失败</strong>
              <p>{error}</p>
            </div>
          </div>
        ) : files.length === 0 ? (
          <EmptyState
            icon="folder"
            title="还没有归档文件"
            description="提交留证成功后，可以在结果页点击“上传原文并关联”，文件会出现在这里。"
          />
        ) : (
          <div className="table-wrap">
            <table className="data-table">
              <thead>
                <tr>
                  <th>文件</th>
                  <th>SHA-256</th>
                  <th>大小</th>
                  <th>类型</th>
                  <th>所有者</th>
                  <th>上传时间</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {files.map((file) => (
                  <tr key={file.id}>
                    <td>
                      <div className="file-cell">
                        <span className="file-icon">
                          <Icon name="file" size={15} />
                        </span>
                        <div>
                          <div className="file-name">{file.fileName}</div>
                          <div className="muted small mono">fileId #{file.id}</div>
                        </div>
                      </div>
                    </td>
                    <td>
                      <div className="inline-value">
                        <code className="mono small">{shortHash(file.sha256, 12, 8)}</code>
                        <CopyButton text={file.sha256} />
                      </div>
                    </td>
                    <td>{formatBytes(file.sizeBytes)}</td>
                    <td className="muted small">{file.mimeType || "—"}</td>
                    <td className="mono">{file.ownerId}</td>
                    <td>{formatFileTime(file.createdAt)}</td>
                    <td>
                      <div className="button-row">
                        <button
                          type="button"
                          className="btn btn-ghost sm"
                          onClick={() => handleDownload(file)}
                          disabled={workingId === file.id}
                        >
                          {workingId === file.id ? <Spinner /> : <Icon name="download" size={14} />}
                          下载
                        </button>
                        {canDelete(file) ? (
                          <button
                            type="button"
                            className="btn btn-ghost sm danger-text"
                            onClick={() => handleDelete(file)}
                            disabled={workingId === file.id}
                          >
                            <Icon name="trash" size={14} />
                            删除
                          </button>
                        ) : null}
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}

        <div className="button-row audit-pagination">
          <button
            type="button"
            className="btn btn-ghost sm"
            onClick={() => setPage((current) => Math.max(1, current - 1))}
            disabled={loading || page <= 1}
          >
            上一页
          </button>
          <button
            type="button"
            className="btn btn-ghost sm"
            onClick={() => setPage((current) => Math.min(totalPages, current + 1))}
            disabled={loading || page >= totalPages}
          >
            下一页
          </button>
        </div>
      </div>
    </div>
  );
}
