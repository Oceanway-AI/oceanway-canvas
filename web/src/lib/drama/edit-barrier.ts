export type DramaSavedSegmentVersion = { id: string; revision: number };

export type DramaEditParticipant = {
    changed: () => boolean;
    save: () => Promise<void>;
    discard: () => void;
    preserve?: () => Promise<void>;
    savedSegments?: () => DramaSavedSegmentVersion[];
};

/** Coordinates mounted editors only. Server revisions and persisted recovery remain owned by their domain APIs. */
export class DramaEditBarrier {
    private participants = new Map<string, DramaEditParticipant>();
    private pending?: Promise<DramaSavedSegmentVersion[]>;

    register(id: string, participant: DramaEditParticipant) {
        this.participants.set(id, participant);
        return () => {
            if (this.participants.get(id) === participant) this.participants.delete(id);
        };
    }

    changed() {
        return Boolean(this.pending) || [...this.participants.values()].some((participant) => participant.changed());
    }

    flush() {
        if (this.pending) return this.pending;
        const operation = (async () => {
            const saved: DramaSavedSegmentVersion[] = [];
            for (const participant of this.participants.values()) {
                if (participant.changed()) {
                    await participant.save();
                    saved.push(...(participant.savedSegments?.() || []));
                }
            }
            return saved;
        })();
        this.pending = operation.finally(() => {
            this.pending = undefined;
        });
        return this.pending;
    }

    discard() {
        if (this.pending) return false;
        for (const participant of this.participants.values()) participant.discard();
        return true;
    }

    canPreserve() {
        return !this.pending && [...this.participants.values()].filter((item) => item.changed()).every((item) => Boolean(item.preserve));
    }

    async preserve() {
        if (this.pending) await this.pending;
        for (const participant of this.participants.values()) {
            if (!participant.changed()) continue;
            if (!participant.preserve) throw new Error("部分修改尚不支持本机保存，请先保存到作品或留在当前页");
            await participant.preserve();
        }
    }
}
