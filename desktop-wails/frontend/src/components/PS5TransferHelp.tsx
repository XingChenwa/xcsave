import {uiText} from '../i18n';

/** Also available before connecting: errors on the console may never reach the client. */
export function PS5TransferHelp({expanded = false}: {expanded?: boolean}) {
    return <details className="ps5-transfer-help" open={expanded}>
        <summary>{uiText("PS5 传输常见问题与处理方法")}</summary>
        <ul>
            <li><strong>{uiText("PS5 提示「无法传输数据」")}</strong>
                <p>{uiText("可能是目标用户下仍保留本游戏的旧存档。先取消本次传输，确认原始备份完整且可以恢复，再在 PS5 存档管理中仅删除目标游戏的旧存档，然后重新传回。不要删除其他游戏或其他用户的数据。")}</p>
                <p>{uiText("这不是唯一原因；若旧存档已删除仍失败，请记录主机错误代码，核对用户、游戏版本和网络连接，保留备份再排查。")}</p>
            </li>
            <li><strong>{uiText("找不到 xcsaveps5，或连接中断")}</strong>
                <p>{uiText("确认 PS5 与客户端在同一局域网，允许客户端访问本地网络，并检查防火墙或访客网络隔离。传输过程中保持应用开启，不要切换网络、测试网络连接或关闭主机。")}</p>
            </li>
            <li><strong>{uiText("传回成功后仍是旧进度，或游戏无法读取")}</strong>
                <p>{uiText("在游戏的「加载游戏」中选择本次修改的槽位，核对游戏版本、目标用户及云存档同步情况。无法读取时先恢复原始备份，不要反复覆盖。")}</p>
            </li>
        </ul>
    </details>;
}
