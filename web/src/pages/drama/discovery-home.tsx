import { useEffect, useRef, useState, type KeyboardEvent } from "react";
import { ArrowRight, BookOpen, ChevronLeft, ChevronRight, Clapperboard, Compass, FileText, Images, Layers, Pause, Play, Search, X } from "lucide-react";
import { Link } from "react-router";

import { appURL } from "@/lib/app-path";
import content from "./discovery-content.json";
import "./discovery-home.css";
import "./discovery-host.css";

type Work = (typeof content.works)[number];
const imagePath = (name: string) => appURL(`/brand/drama/discovery/${name}`);
const workImage = (work: Work) => imagePath(`work-${work.id.padStart(2, "0")}.jpg`);
const quickActions = [
    { id: "drama", title: "创作一键流", description: "从故事到镜头", Icon: Clapperboard, to: "/drama/film" },
    { id: "canvas", title: "无限画布", description: "创意驰骋，随心造景", Icon: Layers, to: "/canvas" },
    { id: "asset", title: "免费资产", description: "角色、场景与道具", Icon: Images, to: "/drama/assets" },
    { id: "script", title: "剧本中心", description: "灵感落笔，故事成形", Icon: FileText, to: "/drama/scripts" },
];
const categories = ["全部", "精选画布", "教育生活", "专业影视", "创作工具箱", "声漫剧场"];
const sections = [
    { id: "workshop", title: "创作工坊", Icon: Compass },
    { id: "drama", title: "爆款 AI 剧", Icon: Clapperboard },
    { id: "assets", title: "免费资产", Icon: Images },
    { id: "scripts", title: "剧本广场", Icon: FileText },
    { id: "ip", title: "IP 广场", Icon: BookOpen },
] as const;
type Section = (typeof sections)[number]["id"];

function PublicImage({ src, alt, eager = false }: { src: string; alt: string; eager?: boolean }) {
    const [failed, setFailed] = useState(false);
    return failed ? (
        <span className="discovery-cover-unavailable" role="img" aria-label={`${alt}：图片暂不可用`}>
            图片暂不可用
        </span>
    ) : (
        <img src={src} alt={alt} loading={eager ? "eager" : "lazy"} decoding="async" onError={() => setFailed(true)} />
    );
}

// Keep the original carousel behavior; banners navigate within the product.
function HomeCarousel() {
    const [active, setActive] = useState(0);
    const [paused, setPaused] = useState(false);
    const [hovered, setHovered] = useState(false);
    const [focused, setFocused] = useState(false);
    const [reduced, setReduced] = useState(true);
    const touch = useRef<number | null>(null);
    const slides = content.slides;
    const move = (direction: number) => setActive((value) => (value + direction + slides.length) % slides.length);
    useEffect(() => {
        const preference = window.matchMedia("(prefers-reduced-motion: reduce)");
        const update = () => setReduced(preference.matches);
        update();
        preference.addEventListener("change", update);
        return () => preference.removeEventListener("change", update);
    }, []);
    useEffect(() => {
        if (paused || hovered || focused || reduced) return;
        const timer = window.setInterval(() => {
            if (!document.hidden) setActive((value) => (value + 1) % slides.length);
        }, 6000);
        return () => window.clearInterval(timer);
    }, [paused, hovered, focused, reduced, slides.length]);

    return (
        <section
            className="discovery-carousel"
            aria-label="首页轮播"
            aria-roledescription="轮播"
            onMouseEnter={() => setHovered(true)}
            onMouseLeave={() => setHovered(false)}
            onFocusCapture={() => setFocused(true)}
            onBlurCapture={(event) => {
                if (!event.currentTarget.contains(event.relatedTarget)) setFocused(false);
            }}
            onKeyDown={(event) => {
                if (event.key === "ArrowLeft" || event.key === "ArrowRight") {
                    event.preventDefault();
                    move(event.key === "ArrowLeft" ? -1 : 1);
                }
            }}
        >
            <div
                className="discovery-carousel-stage"
                onTouchStart={(event) => {
                    touch.current = event.touches[0]?.clientX ?? null;
                }}
                onTouchEnd={(event) => {
                    if (touch.current !== null) {
                        const distance = (event.changedTouches[0]?.clientX ?? touch.current) - touch.current;
                        if (Math.abs(distance) > 45) move(distance < 0 ? 1 : -1);
                    }
                    touch.current = null;
                }}
            >
                {slides.map((slide, index) => {
                    const relative = (index - active + slides.length) % slides.length;
                    const offset = relative > Math.floor(slides.length / 2) ? relative - slides.length : relative;
                    const artwork = (
                        <>
                            <PublicImage src={appURL(slide.image)} alt="" eager />
                            <span className="discovery-banner-copy">
                                <small>{slide.subtitle}</small>
                                <strong>{slide.title}</strong>
                                <span>
                                    开始探索 <ArrowRight size={14} aria-hidden />
                                </span>
                            </span>
                        </>
                    );
                    return (
                        <div className={`discovery-slide discovery-slide-${offset === 0 ? "center" : offset < 0 ? "left" : "right"} ${Math.abs(offset) > 1 ? "discovery-slide-hidden" : ""}`} aria-hidden={Math.abs(offset) > 1 || undefined} key={slide.id}>
                            {offset === 0 ? (
                                <Link to={slide.to} aria-label={slide.title}>
                                    {artwork}
                                </Link>
                            ) : (
                                <button type="button" aria-label={`切换到${slide.title}`} onClick={() => move(offset)} tabIndex={-1}>
                                    {artwork}
                                </button>
                            )}
                        </div>
                    );
                })}
                <button type="button" className="discovery-carousel-arrow previous" aria-label="上一张" title="上一张" onClick={() => move(-1)}>
                    <ChevronLeft size={22} />
                </button>
                <button type="button" className="discovery-carousel-arrow next" aria-label="下一张" title="下一张" onClick={() => move(1)}>
                    <ChevronRight size={22} />
                </button>
            </div>
            <div className="discovery-carousel-controls">
                <div className="discovery-carousel-dots" aria-label="轮播切换">
                    {slides.map((slide, index) => (
                        <button type="button" key={slide.id} aria-label={`切换到第 ${index + 1} 张：${slide.title}`} aria-pressed={index === active} onClick={() => setActive(index)} />
                    ))}
                </div>
                <button type="button" className="discovery-carousel-pause" aria-label={paused ? "播放轮播" : "暂停轮播"} title={paused ? "播放轮播" : "暂停轮播"} aria-pressed={paused} onClick={() => setPaused((value) => !value)}>
                    {paused ? <Play size={13} /> : <Pause size={13} />}
                </button>
            </div>
        </section>
    );
}

function WorkPreview({ work, onClose }: { work: Work; onClose: () => void }) {
    const dialog = useRef<HTMLDialogElement>(null);
    useEffect(() => {
        const element = dialog.current;
        const previous = document.activeElement as HTMLElement | null;
        element?.showModal();
        return () => {
            element?.close();
            previous?.focus({ preventScroll: true });
        };
    }, []);
    return (
        <dialog
            ref={dialog}
            className="discovery-preview"
            aria-labelledby="discovery-preview-title"
            onCancel={(event) => {
                event.preventDefault();
                onClose();
            }}
            onClick={(event) => {
                if (event.target === event.currentTarget) onClose();
            }}
        >
            <div className="discovery-preview-content">
                <button type="button" className="discovery-preview-close" aria-label="关闭作品预览" title="关闭作品预览" onClick={onClose}>
                    <X size={21} />
                </button>
                <div className="discovery-preview-image">
                    <PublicImage src={workImage(work)} alt={work.title} eager />
                </div>
                <div className="discovery-preview-info">
                    <h2 id="discovery-preview-title">{work.title}</h2>
                    <div className="discovery-tags">
                        {work.categories.map((category) => (
                            <span key={category}>{category}</span>
                        ))}
                    </div>
                    <h3>
                        <BookOpen size={14} aria-hidden />
                        作品简介
                    </h3>
                    <p className="discovery-preview-description">{work.description || "暂无简介"}</p>
                    <div className="discovery-preview-actions">
                        <Link className="drama-discovery-button is-primary" to="/canvas" onClick={onClose}>
                            去创作 <ArrowRight size={15} />
                        </Link>
                    </div>
                </div>
            </div>
        </dialog>
    );
}

function UnavailableSection({ section }: { section: Exclude<Section, "workshop"> }) {
    const { title, Icon } = sections.find((entry) => entry.id === section)!;
    const entry = section === "drama" ? { to: "/drama/film", label: "进入影视制作" } : section === "assets" ? { to: "/drama/assets", label: "打开资产库" } : { to: "/drama/scripts", label: "进入剧本中心" };
    return (
        <div className="discovery-empty" role="status">
            <Icon size={30} strokeWidth={1.5} aria-hidden />
            <h2>{title}</h2>
            <p>{section === "assets" ? "官方免费资产目录暂未开放。" : `${title}暂未开放。`}</p>
            <Link className="drama-discovery-button" to={entry.to}>
                {entry.label}
                <ArrowRight size={16} />
            </Link>
        </div>
    );
}

export function DramaDiscoveryHome() {
    const [section, setSection] = useState<Section>("workshop");
    const [category, setCategory] = useState("全部");
    const [query, setQuery] = useState("");
    const [preview, setPreview] = useState<Work | null>(null);
    const tabs = useRef<(HTMLButtonElement | null)[]>([]);
    const results = content.works.filter((work) => (category === "全部" || work.categories.includes(category)) && work.title.toLocaleLowerCase().includes(query.trim().toLocaleLowerCase()));
    function switchTab(event: KeyboardEvent<HTMLButtonElement>, index: number) {
        let next = index;
        if (event.key === "ArrowRight") next = (index + 1) % sections.length;
        else if (event.key === "ArrowLeft") next = (index + sections.length - 1) % sections.length;
        else if (event.key === "Home") next = 0;
        else if (event.key === "End") next = sections.length - 1;
        else return;
        event.preventDefault();
        setSection(sections[next].id);
        tabs.current[next]?.focus();
    }
    return (
        <div className="discovery-home post-discovery-home">
            <section className="post-discovery-entry" aria-label="创作入口">
                <header className="post-discovery-heading">
                    <div>
                        <span className="pw-eyebrow">OCEANWAY / CREATIVE WORKSPACE</span>
                        <h1>OceanWay Drama</h1>
                        <p className="discovery-tagline">让灵感，成为影像。</p>
                    </div>
                    <div className="post-discovery-caption">
                        <span>
                            <Clapperboard size={14} aria-hidden />
                            从故事到镜头
                        </span>
                        <small>YOUR NEXT STORY STARTS HERE</small>
                    </div>
                </header>
                <nav className="discovery-quick-actions" aria-label="开始创作">
                    {quickActions.map((action) => (
                        <Link key={action.id} to={action.to} className="discovery-quick-card">
                            <span className="discovery-quick-copy">
                                <strong>
                                    <action.Icon size={17} aria-hidden />
                                    {action.title}
                                </strong>
                                <span>{action.description}</span>
                            </span>
                            <img src={imagePath(`quick-${action.id}.png`)} alt="" width={70} height={50} />
                            <ArrowRight className="discovery-quick-arrow" size={18} aria-hidden />
                        </Link>
                    ))}
                </nav>
            </section>
            <HomeCarousel />
            <section className="discovery-explore" aria-label="发现创作">
                <div className="discovery-section-tabs" role="tablist" aria-label="发现栏目">
                    {sections.map(({ id, title, Icon }, index) => (
                        <button
                            type="button"
                            key={id}
                            ref={(element) => {
                                tabs.current[index] = element;
                            }}
                            id={`discovery-tab-${id}`}
                            role="tab"
                            aria-selected={section === id}
                            aria-controls="discovery-panel"
                            tabIndex={section === id ? 0 : -1}
                            onKeyDown={(event) => switchTab(event, index)}
                            onClick={() => setSection(id)}
                        >
                            <Icon size={16} aria-hidden />
                            {title}
                        </button>
                    ))}
                </div>
                <div id="discovery-panel" role="tabpanel" aria-labelledby={`discovery-tab-${section}`} tabIndex={0}>
                    {section === "workshop" ? (
                        <>
                            <div className="discovery-filters">
                                <div className="discovery-categories" aria-label="创作分类">
                                    {categories.map((value) => (
                                        <button type="button" key={value} aria-pressed={category === value} onClick={() => setCategory(value)}>
                                            {value}
                                        </button>
                                    ))}
                                </div>
                                <label className="discovery-search">
                                    <Search size={18} aria-hidden />
                                    <input type="search" aria-label="搜索作品" placeholder="请输入视频名称" value={query} onChange={(event) => setQuery(event.target.value)} />
                                    {query && (
                                        <button type="button" aria-label="清空搜索" title="清空搜索" onClick={() => setQuery("")}>
                                            <X size={14} />
                                        </button>
                                    )}
                                </label>
                            </div>
                            <div className="discovery-work-grid">
                                {results.map((work) => (
                                    <button type="button" className="discovery-work-card" key={work.id} onClick={() => setPreview(work)} aria-label={`查看作品 ${work.title}`}>
                                        <span className="discovery-work-cover">
                                            <PublicImage src={workImage(work)} alt={work.title} />
                                            <span className="discovery-work-open">
                                                查看作品 <ArrowRight size={15} aria-hidden />
                                            </span>
                                        </span>
                                        <strong title={work.title}>{work.title}</strong>
                                    </button>
                                ))}
                            </div>
                            {!results.length && (
                                <div className="discovery-empty" role="status">
                                    <p>没有找到匹配的作品</p>
                                    <button
                                        type="button"
                                        className="drama-discovery-button"
                                        onClick={() => {
                                            setCategory("全部");
                                            setQuery("");
                                        }}
                                    >
                                        查看全部作品
                                    </button>
                                </div>
                            )}
                        </>
                    ) : (
                        <UnavailableSection section={section} />
                    )}
                </div>
            </section>
            {preview && <WorkPreview work={preview} onClose={() => setPreview(null)} />}
        </div>
    );
}
