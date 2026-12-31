import {useCallback, useEffect, useRef, useState} from 'react';
import {cleanError} from '../../lib/format';

type Status = 'loading' | 'ready' | 'failed' | 'cancelled' | 'timedout';

/** Presentation state only: this hook neither runs nor restarts a module. */
export function useReadFeedback<T>(load: () => Promise<T>, timeoutMs = 120_000) {
    const [attempt, setAttempt] = useState(0);
    const [data, setData] = useState<T>();
    const [status, setStatus] = useState<Status>('loading');
    const [pending, setPending] = useState(true);
    const [error, setError] = useState('');
    const cancelRef = useRef<() => void>(() => {});
    useEffect(() => {
        let disposed = false;
        let ignored = false;
        setStatus('loading');
        setPending(true);
        setError('');
        const finishWaiting = (next: Status, message: string) => {
            if (disposed || ignored) return;
            ignored = true;
            clearTimeout(timer);
            setStatus(next);
            setError(message);
        };
        const timer = window.setTimeout(() => finishWaiting('timedout', '等待结果超时，当前数据和保存状态尚未确认。后台请求可能仍在运行；需要结束会话时请使用顶部的停止按钮。'), timeoutMs);
        cancelRef.current = () => finishWaiting('cancelled', '已停止等待，未确认保存状态。后台请求可能仍在运行；需要结束会话时请使用顶部的停止按钮。');
        void Promise.resolve().then(load).then(value => {
            if (!disposed && !ignored) {
                setData(value);
                setStatus('ready');
            }
        }).catch(cause => {
            if (!disposed && !ignored) {
                setError(cleanError(cause));
                setStatus('failed');
            }
        }).finally(() => {
            clearTimeout(timer);
            if (!disposed) setPending(false);
        });
        return () => {
            disposed = true;
            clearTimeout(timer);
        };
    }, [load, timeoutMs, attempt]);
    return {data, status, pending, error, loading: status === 'loading',
        cancel: useCallback(() => cancelRef.current(), []),
        retry: () => {if (!pending) setAttempt(value => value + 1);}};
}
