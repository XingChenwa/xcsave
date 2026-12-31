import {uiText} from '../../../i18n';
import {platformById, type LibraryPlatformFilter} from '../../../game-modules';
import {Icon} from '../../../components/Icon';

export function LibraryEmptyState({platform, onOpenDevices, onOpenDocs}: {
    platform: LibraryPlatformFilter;
    onOpenDevices: () => void;
    onOpenDocs: () => void;
}) {
    const platformName = platform === 'all' ? '' : platformById(platform)?.shortLabel || '';
    return (
        <section className="studio-card lib-empty-card">
            <div className="lib-empty-main">
                <span className="lib-empty-icon"><Icon name="gamepad" size={30}/></span>
                <div>
                    <h2>{uiText("还没有安装")} {platformName}{uiText("编辑器")}</h2>
                    <p>{uiText("你仍然可以连接 PS5、下载并备份存档。需要编辑时，再安装对应游戏的模块。")}</p>
                </div>
            </div>
            <div className="lib-empty-actions">
                <button type="button" className="btn primary" onClick={onOpenDevices}><Icon name="download" size={15}/>{uiText("前往下载存档")}</button>
                <button type="button" className="btn" onClick={onOpenDocs}>{uiText("查看安装指南")}</button>
            </div>
        </section>
    );
}
