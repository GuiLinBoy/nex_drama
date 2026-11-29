import { create } from 'zustand';

export interface ToastMsg {
  id: string;
  tone: 'info' | 'success' | 'error';
  text: string;
}

interface UIState {
  theme: 'dark' | 'light';
  taskDrawerOpen: boolean;
  toasts: ToastMsg[];
  toggleTheme: () => void;
  setTaskDrawerOpen: (open: boolean) => void;
  pushToast: (tone: ToastMsg['tone'], text: string) => void;
  dismissToast: (id: string) => void;
}

const initialTheme = (typeof localStorage !== 'undefined' && localStorage.getItem('nex_drama_theme') === 'light') ? 'light' : 'dark';
if (typeof document !== 'undefined') {
  document.documentElement.classList.toggle('light', initialTheme === 'light');
  document.documentElement.classList.toggle('dark', initialTheme === 'dark');
}

export const useUIStore = create<UIState>((set) => ({
  theme: initialTheme,
  taskDrawerOpen: false,
  toasts: [],
  toggleTheme: () =>
    set((state) => {
      const next = state.theme === 'dark' ? 'light' : 'dark';
      localStorage.setItem('nex_drama_theme', next);
      document.documentElement.classList.toggle('light', next === 'light');
      document.documentElement.classList.toggle('dark', next === 'dark');
      return { theme: next };
    }),
  setTaskDrawerOpen: (open) => set({ taskDrawerOpen: open }),
  pushToast: (tone, text) => {
    const id = `${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
    set((s) => ({ toasts: [...s.toasts.slice(-4), { id, tone, text }] }));
    setTimeout(() => {
      set((s) => ({ toasts: s.toasts.filter((t) => t.id !== id) }));
    }, 4500);
  },
  dismissToast: (id) => set((s) => ({ toasts: s.toasts.filter((t) => t.id !== id) })),
}));
