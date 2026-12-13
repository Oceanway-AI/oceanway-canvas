import { useDramaApp } from "./feedback-center";
import { createContext, useContext, useEffect, useRef, useState } from "react";
import { Button } from "antd";
import { useBlocker } from "react-router";

import { AppModal } from "@/components/ui/product/app-modal";
import { DramaEditBarrier, type DramaEditParticipant } from "@/lib/drama/edit-barrier";

export const DramaEditContext = createContext<DramaEditBarrier | null>(null);

export function useDramaLocalTransition() {
    const barrier = useContext(DramaEditContext);
    const { message } = useDramaApp();
    return async (action: () => void) => {
        try {
            await barrier?.flush();
            action();
        } catch (reason) {
            message.error(reason instanceof Error ? reason.message : "请先保存当前修改");
        }
    };
}

export function useDramaEditParticipant(id: string, participant: DramaEditParticipant) {
    const barrier = useContext(DramaEditContext);
    const latest = useRef(participant);
    latest.current = participant;
    useEffect(
        () =>
            barrier?.register(id, {
                changed: () => latest.current.changed(),
                save: () => latest.current.save(),
                discard: () => latest.current.discard(),
                savedSegments: () => latest.current.savedSegments?.() || [],
                ...(participant.preserve ? { preserve: () => latest.current.preserve!() } : {}),
            }),
        [barrier, id],
    );
}

export function useDramaEditGuard(projectId: string) {
    const [barrier] = useState(() => new DramaEditBarrier());
    const [saving, setSaving] = useState(false);
    const [error, setError] = useState("");
    const blocker = useBlocker(({ currentLocation, nextLocation }) => {
        const current = new URLSearchParams(currentLocation.search),
            next = new URLSearchParams(nextLocation.search);
        if ((current.get("view") === "settings" || current.get("panel") === "settings") && (next.get("view") === "settings" || next.get("panel") === "settings")) {
            current.delete("section");
            next.delete("section");
        }
        return (currentLocation.pathname !== nextLocation.pathname || current.toString() !== next.toString()) && barrier.changed();
    });
    useEffect(() => {
        const warn = (event: BeforeUnloadEvent) => {
            if (!barrier.changed()) return;
            event.preventDefault();
            event.returnValue = "";
        };
        window.addEventListener("beforeunload", warn);
        return () => window.removeEventListener("beforeunload", warn);
    }, [barrier, projectId]);
    useEffect(() => {
        if (blocker.state !== "blocked") setError("");
    }, [blocker.state]);
    const saveAndLeave = async (local = false) => {
        setSaving(true);
        setError("");
        try {
            if (local) await barrier.preserve();
            else await barrier.flush();
            if (blocker.state === "blocked") blocker.proceed();
        } catch (reason) {
            setError(reason instanceof Error ? reason.message : "保存失败，修改仍保留在当前页面");
        } finally {
            setSaving(false);
        }
    };
    const dialog = (
        <AppModal
            open={blocker.state === "blocked"}
            title="当前内容尚未保存"
            onCancel={() => !saving && blocker.state === "blocked" && blocker.reset()}
            closable={!saving}
            maskClosable={!saving}
            footer={[
                <Button
                    key="discard"
                    danger
                    disabled={saving}
                    onClick={() => {
                        if (barrier.discard() && blocker.state === "blocked") blocker.proceed();
                    }}
                >
                    放弃修改并离开
                </Button>,
                <Button key="save" type="primary" loading={saving} onClick={() => void saveAndLeave()}>
                    保存后离开
                </Button>,
                error && barrier.canPreserve() ? (
                    <Button key="local" disabled={saving} onClick={() => void saveAndLeave(true)}>
                        仅保存到本机并离开
                    </Button>
                ) : null,
            ]}
        >
            <p>保存修改后离开，或放弃本次修改。关闭此窗口可继续编辑。</p>
            {error ? (
                <p role="alert" className="text-[var(--text-error)]">
                    {error}
                </p>
            ) : null}
        </AppModal>
    );
    return { barrier, dialog };
}
