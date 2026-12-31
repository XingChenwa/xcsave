import {useEffect, useState} from 'react';
import {Icon} from '../../components/Icon';

export function ReadFeedback({loading, error, pending, onCancel, onRetry}: {
    loading: boolean; error: string; pending: boolean; onCancel: () => void; onRetry: () => void;
}) {
    const [seconds, setSeconds] = useState(0);
    useEffect(() => {
        setSeconds(0);
        if (!loading) return;
        const started = Date.now();
        const timer = window.setInterval(() => setSeconds(Math.floor((Date.now() - started) / 1000)), 1000);
        return () => window.clearInterval(timer);
    }, [loading]);
    if (!loading && !error) return null;
    return <section className="module-read-feedback" aria-busy={loading}>
        {loading ? <>
            <p role="status"><Icon name="clock" size={18}/>正在等待读取结果{seconds > 0 ? ` · ${seconds} 秒` : '…'}</p>
            <small>尚未确认数据是否可用。你可以停止等待，或使用顶部停止按钮结束会话。</small>
            <button type="button" className="btn sm" onClick={onCancel}>停止等待</button>
        </> : <>
            <p role="alert">{error}</p>
            <small>{pending ? '后台请求仍未结束，暂不重复发起读取。' : '当前状态尚未确认，保存和传回操作暂不可用。'}</small>
            <button type="button" className="btn sm" disabled={pending} onClick={onRetry}>重新读取状态</button>
        </>}
    </section>;
}
