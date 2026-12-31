import {uiText} from '../../../i18n';
import {Icon} from '../../../components/Icon';

export function WorkbenchQuickActionsCard({
    onOpenDevices,
    onOpenSaves,
    onOpenStore,
    onOpenGroup,
}: {
    onOpenDevices: () => void;
    onOpenSaves: () => void;
    onOpenStore: () => void;
    onOpenGroup: () => void;
}) {
    const actions = [
        ['upload', uiText("传回 PS5"), uiText("在存档库选择要传回的备份"), onOpenSaves],
        ['console', uiText("管理主机"), uiText("配对主机与下载存档"), onOpenDevices],
        ['box', uiText("浏览模块"), uiText("为游戏安装存档编辑器"), onOpenStore],
        ['chat', uiText("官方 QQ 群"), uiText("反馈问题，交流存档与模块"), onOpenGroup],
    ] as const;
    return (
        <section className="wb-actions">
            <h2>{uiText("快捷操作")}</h2>
            {actions.map(([icon, title, detail, run]) => (
                <button key={icon} onClick={run}>
                    <i>
                        <Icon name={icon} size={20} />
                    </i>
                    <span>
                        <strong>{title}</strong>
                        <small>{detail}</small>
                    </span>
                    <Icon name="chevron-right" size={16} />
                </button>
            ))}
        </section>
    );
}
