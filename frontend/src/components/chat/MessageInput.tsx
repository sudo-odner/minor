import { useRef, useState, type FormEvent } from "react";
import { Paperclip, Send, X } from "lucide-react";

export default function MessageInput({ onSend, placeholder, allowFiles }: {
  onSend: (content: string, file?: File) => Promise<void>;
  placeholder: string;
  allowFiles: boolean;
}) {
  const [text, setText] = useState("");
  const [file, setFile] = useState<File>();
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  const fileInput = useRef<HTMLInputElement>(null);

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (pending || (!text.trim() && !file)) return;
    if (file && file.size > 10 * 1024 * 1024) {
      setError("Размер файла превышает 10 МиБ.");
      return;
    }
    setPending(true);
    setError("");
    try {
      await onSend(text.trim(), file);
      setText("");
      setFile(undefined);
      if (fileInput.current) fileInput.current.value = "";
    } catch (cause: any) {
      setError(cause?.response?.status === 403 ? "У вас нет права отправлять сообщения или файлы сюда." : "Отправка не удалась. Попробуйте ещё раз.");
    } finally {
      setPending(false);
    }
  }

  return <form onSubmit={submit} className="shrink-0 border-t border-brand-blue-light bg-white p-4">
    {file && <div className="mb-2 flex w-fit max-w-full items-center gap-2 rounded-lg bg-brand-blue-light/60 px-3 py-1.5 text-sm text-brand-blue">
      <Paperclip size={15} /><span className="truncate">{file.name}</span>
      <button type="button" aria-label="Убрать вложение" disabled={pending} onClick={() => {
        setFile(undefined);
        if (fileInput.current) fileInput.current.value = "";
      }}><X size={16} /></button>
    </div>}
    <div className="flex items-center gap-3 rounded-xl border border-brand-blue-light bg-gray-50 px-3 py-2 focus-within:border-brand-blue">
      {allowFiles && <>
        <input ref={fileInput} hidden type="file" onChange={(event) => {
          setFile(event.target.files?.[0]);
          setError("");
        }} />
        <button type="button" aria-label="Прикрепить файл" title="Прикрепить файл до 10 МиБ"
          className="rounded-lg p-2 text-brand-blue hover:bg-brand-blue-light" disabled={pending}
          onClick={() => fileInput.current?.click()}><Paperclip size={19} /></button>
      </>}
      <input aria-label={placeholder} placeholder={placeholder} value={text} disabled={pending}
        className="min-w-0 flex-1 bg-transparent text-sm text-gray-800 outline-none"
        onChange={(event) => setText(event.target.value)} />
      <button type="submit" aria-label="Отправить" disabled={pending || (!text.trim() && !file)}
        className="rounded-lg bg-brand-blue p-2 text-white disabled:opacity-40"><Send size={17} /></button>
    </div>
    {error && <p role="alert" className="mt-2 text-sm text-red-700">{error}</p>}
  </form>;
}
