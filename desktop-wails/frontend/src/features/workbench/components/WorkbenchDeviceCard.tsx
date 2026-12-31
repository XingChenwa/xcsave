import {uiText} from '../../../i18n';
import {isPS5TransferActive, usePS5Transfer} from '../../../hooks/usePS5Transfer';
import {Icon} from '../../../components/Icon';

export function WorkbenchDeviceCard({
    bridged,
    backupCount,
    onOpenDevices,
}: {
    bridged: boolean;
    backupCount: number;
    onOpenDevices: () => void;
}) {
    const {status} = usePS5Transfer();
    const active = isPS5TransferActive(status);
    const known = Boolean(status?.hostId || status?.host);
    return (
        <section className="wb-device">
            <h2>{uiText("主机状态")}</h2>
            <span className={active ? 'is-live' : ''}>
                {active ? uiText("传输中") : known ? uiText("最近会话") : bridged ? uiText("待配对") : uiText("未连接引擎")}
            </span>
            <strong>{known ? status?.name || uiText('PS5 主机') : 'PlayStation 5'}</strong>
            <small title={status?.message}>
                <Icon name={known ? 'wifi' : 'database'} size={16} />
                {active
                    ? status?.message || uiText('正在传输')
                    : status?.host || (backupCount ? backupCount + uiText(" 个本机备份") : uiText("暂无本机备份"))}
            </small>
            <button className="btn" onClick={onOpenDevices}>
                {known ? uiText("管理设备") : uiText("连接 PS5")}
                <Icon name="arrow-right" size={15} />
            </button>
        </section>
    );
}
