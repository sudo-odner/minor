import { useState, type FormEvent } from "react";
import { api } from "../../api/axios";

interface UploadedFile {
  id: string;
  name: string;
  size: number;
}

export default function FilePanel() {
  const [files, setFiles] = useState<UploadedFile[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  async function upload(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = event.currentTarget;
    const data = new FormData(form);
    const file = data.get("file");
    if (!(file instanceof File) || !file.name) return;
    setError("");
    setBusy(true);
    try {
      const response = await api.post<UploadedFile>("/uploads", data, {
        headers: { "Content-Type": undefined },
      });
      setFiles((current) => [response.data, ...current]);
      form.reset();
    } catch (cause: any) {
      setError(cause?.response?.status === 413 ? "Файл больше 10 МиБ." : "Загрузка не удалась.");
    } finally {
      setBusy(false);
    }
  }

  async function download(file: UploadedFile) {
    setError("");
    try {
      const response = await api.get<Blob>(`/uploads/${file.id}`, { responseType: "blob" });
      const url = URL.createObjectURL(response.data);
      const link = document.createElement("a");
      link.href = url;
      link.download = file.name;
      link.click();
      window.setTimeout(() => URL.revokeObjectURL(url), 1000);
    } catch {
      setError("Не удалось скачать файл.");
    }
  }

  return <section className="border-b border-brand-blue-light bg-white px-5 py-4">
    <h2 className="mb-2 font-semibold text-gray-800">Загрузка файлов</h2>
    <form className="flex flex-wrap items-center gap-3 text-sm" onSubmit={upload}>
      <input aria-label="Файл до 10 МиБ" name="file" type="file" required />
      <button className="rounded-lg bg-brand-blue px-3 py-2 text-white disabled:opacity-50" disabled={busy}>
        {busy ? "Загрузка…" : "Загрузить"}
      </button>
    </form>
    {error && <p role="alert" className="mt-2 text-sm text-red-700">{error}</p>}
    <ul className="mt-2 text-sm">
      {files.map((file) => <li key={file.id} className="flex items-center gap-3 py-1">
        <span className="break-all">{file.name}</span>
        <span className="text-gray-500">{file.size.toLocaleString("ru-RU")} байт</span>
        <button className="text-brand-blue underline" onClick={() => void download(file)}>Скачать</button>
      </li>)}
    </ul>
  </section>;
}
