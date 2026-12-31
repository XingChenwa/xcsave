import {useLayoutEffect, useRef} from 'react';
import {createApp, h, shallowRef, type Component, type ShallowRef} from 'vue';

/**
 * Keep Vue state and focus across host updates. The existing Wails hooks own
 * the objects in model, so only observe replacement of the view model.
 */
export function VueView<T>({component, value}: {component: Component; value: T}) {
    const host = useRef<HTMLDivElement>(null);
    const model = useRef<ShallowRef<T> | null>(null);
    useLayoutEffect(() => {
        const state = shallowRef<T>(value);
        model.current = state;
        const app = createApp({render: () => h(component, {model: state.value})});
        app.mount(host.current!);
        return () => {
            model.current = null;
            app.unmount();
        };
    }, [component]);
    useLayoutEffect(() => {
        if (model.current) model.current.value = value;
    }, [value]);
    return <div ref={host} style={{display: 'contents'}}/>;
}
