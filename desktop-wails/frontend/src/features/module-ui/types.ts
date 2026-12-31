export type ModuleUIPresentation = {
  id: string;
  name: string;
  mode: "web" | "form" | "editor";
  url?: string;
  workspaceId?: string;
  sessionId: string;
};
export type ModuleFormValue = string | number | boolean | null;
export type ModuleFormField = {
  id: string;
  label: string;
  type: "text" | "number" | "integer" | "boolean" | "select";
  section?: string;
  unit?: string;
  control?:
    "slider" | "textarea" | "segments" | "search" | "images" | "multiselect";
  visibleWhen?: { field: string; equals: ModuleFormValue };
  enabledWhen?: { field: string; equals: ModuleFormValue };
  step?: number;
  maxLength?: number;
  syncKey?: string;
  help?: string;
  required?: boolean;
  readOnly?: boolean;
  min?: number;
  max?: number;
  options?: { label: string; value: string; image?: string }[];
};
export type EditorCategory = {
  summary?: string[];
  id: string;
  name: string;
  group?: string;
  slot?: string;
  icon?: string;
  layout?: "rows" | "cards" | "table";
  description?: string;
  fields: ModuleFormField[];
  actions?: {
    label: string;
    confirm?: string;
    set: Record<string, ModuleFormValue>;
  }[];
};
export type ModuleFormDocument = {
  state?: EditorState;
  categories?: EditorCategory[];
  schemaVersion: number;
  title: string;
  description?: string;
  message?: string;
  fields: ModuleFormField[];
  values: Record<string, ModuleFormValue>;
};

export type EditorState = {
  revision: string;
  dirty: boolean;
  changeCount: number;
  undoCount: number;
  redoCount: number;
  message?: string;
};
export type EditorQuery = {
  categoryId: string;
  offset: number;
  limit: number;
  search?: string;
  filter?: string;
  params?: Record<string, string>;
};
export type EditorParameter = ModuleFormField & {
  picker?: "catalog" | "file" | "directory" | "save-file";
};
export type EditorCommand = {
  id: string;
  label: string;
  confirm?: string;
  disabled?: string;
  mutates: boolean;
  target?: EditorQuery;
  fields: EditorParameter[];
  values: Record<string, ModuleFormValue>;
};
export type EditorRow = {
  id: string;
  title: string;
  description?: string;
  properties?: { label: string; value: string }[];
  actions: EditorCommand[];
};
export type EditorPage = {
  categoryId: string;
  state: EditorState;
  offset: number;
  limit: number;
  total: number;
  rows: EditorRow[];
  actions: EditorCommand[];
  filters?: { label: string; value: string }[];
  note?: string;
};
export type EditorInvocation = {
  workspaceId: string;
  revision: string;
  query: EditorQuery;
  rowId: string;
  actionId: string;
  values: Record<string, ModuleFormValue>;
  fieldId?: string;
  search?: string;
  offset?: number;
};
export type EditorOptions = {
  options: { label: string; value: string }[];
  total: number;
  offset: number;
};
