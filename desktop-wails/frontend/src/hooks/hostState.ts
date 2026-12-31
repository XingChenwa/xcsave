import {createContext} from 'react';
import type {usePS5BackupsState} from './usePS5Backups';
import type {usePS5TransferState} from './usePS5Transfer';

export const PS5BackupsContext = createContext<ReturnType<typeof usePS5BackupsState> | null>(null);
export const PS5TransferContext = createContext<ReturnType<typeof usePS5TransferState> | null>(null);
