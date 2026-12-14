import { useEffect, useRef, useState } from "react";
import { Headphones, Mic, MicOff, PhoneOff, Video, VideoOff } from "lucide-react";
import { Room, RoomEvent, Track, type LocalVideoTrack, type RemoteVideoTrack } from "livekit-client";
import { api } from "../../api/axios";
import { getServerMembers, type Member } from "../../api/members";

type CameraTrack = LocalVideoTrack | RemoteVideoTrack;

function CameraPreview({ track, local }: { track: CameraTrack; local: boolean }) {
  const ref = useRef<HTMLVideoElement>(null);
  useEffect(() => {
    const element = ref.current;
    if (!element) return;
    track.attach(element);
    return () => { track.detach(element); };
  }, [track]);
  return <video ref={ref} autoPlay playsInline muted={local} className="absolute inset-0 h-full w-full object-cover" />;
}

export default function VoiceRoom({ channelId, channelName, serverId, compact, onJoin }: {
  channelId: string;
  channelName: string;
  serverId: string;
  compact: boolean;
  onJoin: () => void;
}) {
  const roomRef = useRef<Room | null>(null);
  const audioHost = useRef<HTMLDivElement>(null);
  const [members, setMembers] = useState<Member[]>([]);
  const [participants, setParticipants] = useState<string[]>([]);
  const [status, setStatus] = useState<"idle" | "connecting" | "connected" | "reconnecting">("idle");
  const [cameras, setCameras] = useState<Record<string, CameraTrack>>({});
  const [canUseCamera, setCanUseCamera] = useState(false);
  const [cameraPending, setCameraPending] = useState(false);
  const [canSpeak, setCanSpeak] = useState(false);
  const [micEnabled, setMicEnabled] = useState(false);
  const [micPending, setMicPending] = useState(false);
  const [error, setError] = useState("");
  const [audioBlocked, setAudioBlocked] = useState(false);

  useEffect(() => {
    let active = true;
    getServerMembers(serverId).then((list) => {
      if (active) setMembers(list);
    }).catch(() => undefined);
    return () => {
      active = false;
      const room = roomRef.current;
      roomRef.current = null;
      void room?.disconnect();
    };
  }, [serverId]);

  async function join() {
    if (roomRef.current) return;
    onJoin();
    const room = new Room();
    roomRef.current = room;
    setError("");
    setStatus("connecting");
    const updateParticipants = () => {
      if (roomRef.current !== room) return;
      setParticipants([room.localParticipant.identity, ...Array.from(room.remoteParticipants.values()).filter((participant) => participant.isActive).map((participant) => participant.identity)]);
    };
    const updateCameras = () => {
      if (roomRef.current !== room) return;
      const tracks: Record<string, CameraTrack> = {};
      for (const participant of [room.localParticipant, ...room.remoteParticipants.values()]) {
        const publication = participant.getTrackPublication(Track.Source.Camera);
        if (publication?.videoTrack && !publication.isMuted) tracks[participant.identity] = publication.videoTrack;
      }
      setCameras(tracks);
    };
    room.on(RoomEvent.TrackSubscribed, updateCameras);
    room.on(RoomEvent.TrackUnsubscribed, updateCameras);
    room.on(RoomEvent.TrackMuted, updateCameras);
    room.on(RoomEvent.TrackUnmuted, updateCameras);
    room.on(RoomEvent.LocalTrackPublished, updateCameras);
    room.on(RoomEvent.LocalTrackUnpublished, updateCameras);
    room.on(RoomEvent.ParticipantDisconnected, updateCameras);
    room.on(RoomEvent.ParticipantConnected, updateParticipants);
    room.on(RoomEvent.ParticipantActive, updateParticipants);
    room.on(RoomEvent.ParticipantDisconnected, updateParticipants);
    room.on(RoomEvent.Reconnecting, () => {
      if (roomRef.current === room) setStatus("reconnecting");
    });
    room.on(RoomEvent.Reconnected, () => {
      if (roomRef.current === room) setStatus("connected");
      updateParticipants();
    });
    room.on(RoomEvent.TrackSubscribed, (track) => {
      if (roomRef.current === room && track.kind === Track.Kind.Audio) {
        audioHost.current?.append(track.attach());
      }
    });
    room.on(RoomEvent.TrackUnsubscribed, (track) => {
      track.detach().forEach((element) => element.remove());
    });
    room.on(RoomEvent.AudioPlaybackStatusChanged, () => {
      if (roomRef.current === room) setAudioBlocked(!room.canPlaybackAudio);
    });
    room.on(RoomEvent.Disconnected, () => {
      if (roomRef.current !== room) return;
      roomRef.current = null;
      setStatus("idle");
      setParticipants([]);
      setCameras({});
      setMicEnabled(false);
      setAudioBlocked(false);
    });

    try {
      const { data } = await api.post<{ token: string; can_speak: boolean; can_use_camera: boolean }>(`/voice/${channelId}/join`);
      if (roomRef.current !== room) return;
      const protocol = window.location.protocol === "https:" ? "wss:" : "ws:";
      await room.connect(`${protocol}//${window.location.host}`, data.token);
      if (roomRef.current !== room) return;
      setCanSpeak(data.can_speak);
      setCanUseCamera(data.can_use_camera);
      updateCameras();
      setStatus("connected");
      updateParticipants();
    } catch (cause: any) {
      if (roomRef.current !== room) return;
      setError(cause?.response?.status === 403
        ? "У вас нет права входа в этот канал."
        : cause?.response
          ? "Сервис голосовых каналов недоступен."
          : "Не удалось установить голосовое соединение. Попробуйте подключиться ещё раз.");
      await room.disconnect();
      if (roomRef.current === room) {
        roomRef.current = null;
        setStatus("idle");
      }
    }
  }

  async function toggleMicrophone() {
    const room = roomRef.current;
    if (!room || status !== "connected") return;
    setError("");
    setMicPending(true);
    let captured: MediaStreamTrack | undefined;
    let phase: "capture" | "publish" = "publish";
    try {
      if (room.localParticipant.getTrackPublication(Track.Source.Microphone)) {
        await room.localParticipant.setMicrophoneEnabled(!room.localParticipant.isMicrophoneEnabled);
      } else {
        phase = "capture";
        if (!navigator.mediaDevices?.getUserMedia) {
          setError("Браузер не предоставляет доступ к микрофону на этой странице. Откройте приложение через HTTPS или localhost.");
          return;
        }
        const stream = await navigator.mediaDevices.getUserMedia({ audio: true });
        captured = stream.getAudioTracks()[0];
        if (!captured) {
          setError("Браузер не вернул аудиодорожку. Проверьте устройство ввода.");
          return;
        }
        if (roomRef.current !== room) return;
        phase = "publish";
        await room.localParticipant.publishTrack(captured, { source: Track.Source.Microphone });
        captured = undefined;
      }
      if (roomRef.current === room) setMicEnabled(room.localParticipant.isMicrophoneEnabled);
    } catch (cause) {
      if (roomRef.current !== room) return;
      const name = cause instanceof Error ? cause.name : "";
      if (phase === "publish") {
        setError("Не удалось передать звук в комнату. Переподключитесь к голосовому каналу.");
      } else if (name === "NotAllowedError" || name === "SecurityError") {
        setError("Браузер отказал в доступе к микрофону. Проверьте доступ для localhost и разрешения macOS.");
      } else if (name === "NotFoundError") {
        setError("Микрофон не найден. Проверьте устройство ввода в настройках звука.");
      } else {
        setError("Браузер не смог открыть микрофон. Проверьте устройство ввода и закройте другие приложения, использующие его.");
      }
    } finally {
      captured?.stop();
      setMicPending(false);
    }
  }

  async function toggleCamera() {
    const room = roomRef.current;
    if (!room || status !== "connected" || cameraPending) return;
    setError("");
    setCameraPending(true);
    try {
      await room.localParticipant.setCameraEnabled(!room.localParticipant.isCameraEnabled);
    } catch (cause) {
      if (roomRef.current !== room) return;
      const name = cause instanceof Error ? cause.name : "";
      setError(name === "NotAllowedError"
        ? "Разрешите камеру для localhost в настройках браузера."
        : "Не удалось включить камеру. Проверьте устройство и разрешения браузера.");
    } finally {
      setCameraPending(false);
    }
  }

  const connected = status === "connected" || status === "reconnecting";
  const localID = roomRef.current?.localParticipant.identity;
  const cameraEnabled = Boolean(localID && cameras[localID]);
  if (compact && status === "idle") return null;
  return (
    <section className={compact
      ? "order-last shrink-0 border-t border-brand-blue-light bg-brand-blue-light/50 p-2"
      : "flex flex-1 items-start justify-center overflow-auto bg-brand-blue-light/25 p-4 sm:p-8"}>
      <div className={compact
        ? "flex flex-wrap items-center justify-between gap-2 rounded-xl bg-white px-3 py-2"
        : "w-full max-w-4xl rounded-2xl border border-brand-blue-light bg-white p-6 shadow-sm"}>
        <div className="flex items-center gap-3">
          <Headphones className="text-brand-blue" />
          <div>
            <h1 className="text-xl font-bold text-gray-800">{channelName}</h1>
            <p className="text-sm text-gray-500" aria-live="polite">
              {status === "connected" ? "В голосовом канале" : status === "connecting" ? "Подключение…" : status === "reconnecting" ? "Восстанавливаем соединение…" : "Голосовой канал"}
            </p>
          </div>
        </div>
        {connected && !compact && (
          <ul className="my-6 grid grid-cols-1 gap-3 sm:grid-cols-2">
            {participants.map((id) => {
              const profile = members.find((member) => member.user_id === id);
              const name = profile?.nickname || profile?.username || id;
              return <li key={id} className="relative flex aspect-video items-center justify-center overflow-hidden rounded-xl border border-brand-blue-light bg-brand-blue-light/60">
                {cameras[id] ? <CameraPreview track={cameras[id]} local={id === localID} /> :
                  profile?.avatar_url ? <img src={profile.avatar_url} alt="" className="h-16 w-16 rounded-full object-cover" /> :
                    <span className="grid h-16 w-16 place-items-center rounded-full bg-white text-2xl font-bold text-brand-blue">{name.slice(0, 1).toUpperCase()}</span>}
                <span className="absolute bottom-3 left-3 max-w-[90%] truncate rounded-lg bg-white/95 px-2.5 py-1 text-sm font-medium text-gray-800">
                  {name}{id === localID && " (вы)"}
                </span>
              </li>;
            })}
          </ul>
        )}
        <div className={`flex flex-wrap gap-2 ${compact ? "" : "mt-5"}`}>
          {connected ? <>
            {canSpeak && <button className="flex items-center gap-2 rounded-lg bg-brand-blue-light px-4 py-2 text-brand-blue" disabled={status !== "connected" || micPending} onClick={toggleMicrophone}>
              {micEnabled ? <MicOff size={16} /> : <Mic size={16} />}
              {micPending ? "Настройка микрофона…" : micEnabled ? "Выключить микрофон" : "Включить микрофон"}
            </button>}
            {canUseCamera && <button className="flex items-center gap-2 rounded-lg bg-brand-blue-light px-4 py-2 text-brand-blue" disabled={status !== "connected" || cameraPending} onClick={toggleCamera}>
              {cameraEnabled ? <VideoOff size={16} /> : <Video size={16} />}
              {cameraPending ? "Настройка камеры…" : cameraEnabled ? "Выключить камеру" : "Включить камеру"}
            </button>}
            <button className="flex items-center gap-2 rounded-lg bg-red-50 px-4 py-2 text-red-700" onClick={() => void roomRef.current?.disconnect()}>
              <PhoneOff size={16} /> Покинуть канал
            </button>
            {audioBlocked && <button className="rounded-lg border px-4 py-2" onClick={() => void roomRef.current?.startAudio().catch(() => setError("Браузер заблокировал воспроизведение звука."))}>Включить звук</button>}
          </> : <button className="rounded-lg bg-brand-blue px-4 py-2 text-white disabled:opacity-50" onClick={join} disabled={status === "connecting"}>Подключиться</button>}
        </div>
        {error && <p role="alert" className="mt-3 text-sm text-red-700">{error}</p>}
        <div ref={audioHost} />
      </div>
    </section>
  );
}
