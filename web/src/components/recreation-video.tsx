import { useEffect, useState, type ComponentProps } from "react";
import { resolveResourceAccessURL, waitForResourcePreview } from "@/services/api/resources";
import type { RecreationMedia } from "@/services/api/viral-recreations";
import { useUserStore } from "@/stores/use-user-store";

type Props = Omit<ComponentProps<"video">, "src"> & {
    media: Pick<RecreationMedia, "resourceId" | "url">;
    active?: boolean;
};

/** The film can be saved before Platform finishes its browser playback copy. */
export function RecreationVideo({ media, active = true, className, ...props }: Props) {
    const owner = useUserStore((state) => state.user?.id);
    const { resourceId, url } = media;
    const identity = `${owner}:${resourceId}:${url ?? ""}`;
    const [preview, setPreview] = useState<{ identity: string; url: string; failed?: boolean }>();
    useEffect(() => {
        if (!active) return;
        const controller = new AbortController();
        const load = resourceId ? waitForResourcePreview(`resource:${resourceId}`, "playback", controller.signal).then((access) => resolveResourceAccessURL(access.url)) : Promise.resolve(url ? resolveResourceAccessURL(url) : "");
        void load
            .then((value) => {
                if (!controller.signal.aborted) setPreview({ identity, url: value, failed: !value });
            })
            .catch(() => {
                if (!controller.signal.aborted) setPreview({ identity, url: "", failed: true });
            });
        return () => controller.abort();
    }, [active, identity, resourceId, url]);
    if (preview?.identity !== identity || preview.failed) {
        return (
            <span className={`${className ?? ""} flex aspect-video items-center justify-center text-xs text-[var(--text-secondary)]`} role="status">
                {preview?.identity === identity && preview.failed ? "暂时无法播放，可重新打开作品" : active ? "正在准备播放…" : ""}
            </span>
        );
    }
    return <video {...props} className={className} src={preview.url} />;
}
