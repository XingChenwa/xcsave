import {uiText} from '../../i18n';
import {useModuleTransfer} from './ModuleTransferProvider';
export function ModuleTransferBanner({
    onOpenModules,
    onOpenUpdates,
}: {
    onOpenModules: () => void;
    onOpenUpdates: () => void;
}) {
    const transfer = useModuleTransfer();
    const status = transfer.status;
    if (!status || !transfer.busy) return null;
    return (
        <div className="module-transfer-banner" role="status">
            <span>
                {status.kind === 'app' ? uiText("软件更新") : uiText("编辑器安装")} ·{' '}
                {status.message}
            </span>
            <progress max={status.bytesTotal || 1} value={status.bytesDone} />
            <button
                type="button"
                className="studio-text-link"
                onClick={status.kind === 'app' ? onOpenUpdates : onOpenModules}
            >
                {uiText("查看进度")}</button>
        </div>
    );
}
