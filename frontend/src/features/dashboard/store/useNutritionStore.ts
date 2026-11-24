import { create } from "zustand";
import {
  createJSONStorage,
  persist,
  type StateStorage,
} from "zustand/middleware";

export type Entry = { id: string; weight: number | "" };
type NutritionStore = {
  entries: Entry[];
  add: (id: string) => void;
  addWithWeight: (id: string, amount: number) => void;
  replace: (id: string, nextId: string) => void;
  update: (id: string, weight: number | "") => void;
  remove: (id: string) => void;
  clear: () => void;
};

export const NUTRITION_STORAGE_KEY = "nutricount-nutrition-entries";

export const DEFAULT_ENTRIES: Entry[] = [];

export function sanitizePersistedEntries(raw: unknown): Entry[] | null {
  if (!Array.isArray(raw)) {
    return null;
  }

  const seen = new Set<string>();
  const clean: Entry[] = [];

  for (const item of raw) {
    if (!item || typeof item !== "object") {
      continue;
    }
    const { id, weight } = item as { id?: unknown; weight?: unknown };
    if (typeof id !== "string" || id.trim() === "" || seen.has(id)) {
      continue;
    }
    const validWeight =
      weight === "" ||
      (typeof weight === "number" && Number.isFinite(weight) && weight >= 0);
    if (!validWeight) {
      continue;
    }
    seen.add(id);
    clean.push({ id, weight });
  }

  return clean;
}

const safeLocalStorage: StateStorage = {
  getItem: (name) => {
    try {
      if (typeof window === "undefined" || !window.localStorage) {
        return null;
      }
      const raw = window.localStorage.getItem(name);
      if (raw === null) {
        return null;
      }
      JSON.parse(raw);
      return raw;
    } catch {
      return null;
    }
  },
  setItem: (name, value) => {
    try {
      if (typeof window !== "undefined" && window.localStorage) {
        window.localStorage.setItem(name, value);
      }
    } catch {
      // Ignore storage quota or private-mode errors so in-memory state keeps working.
    }
  },
  removeItem: (name) => {
    try {
      if (typeof window !== "undefined" && window.localStorage) {
        window.localStorage.removeItem(name);
      }
    } catch {
      // Ignore storage access errors.
    }
  },
};

export const useNutrition = create<NutritionStore>()(
  persist(
    (set) => ({
      entries: DEFAULT_ENTRIES,
      add: (id) =>
        set((state) => {
          if (id.trim() === "") {
            return state;
          }
          return {
            entries: state.entries.some((item) => item.id === id)
              ? state.entries.map((item) =>
                  item.id === id
                    ? { ...item, weight: (Number(item.weight) || 0) + 100 }
                    : item,
                )
              : [...state.entries, { id, weight: 100 }],
          };
        }),
      addWithWeight: (id, amount) =>
        set((state) => {
          if (id.trim() === "" || !Number.isFinite(amount) || amount <= 0) {
            return state;
          }
          return {
            entries: state.entries.some((item) => item.id === id)
              ? state.entries.map((item) =>
                  item.id === id
                    ? { ...item, weight: (Number(item.weight) || 0) + amount }
                    : item,
                )
              : [...state.entries, { id, weight: amount }],
          };
        }),
      replace: (id, nextId) =>
        set((state) => {
          if (
            nextId.trim() === "" ||
            nextId === id ||
            state.entries.some((item) => item.id === nextId)
          ) {
            return state;
          }
          return {
            entries: state.entries.map((item) =>
              item.id === id ? { ...item, id: nextId } : item,
            ),
          };
        }),
      update: (id, weight) =>
        set((state) => {
          if (weight !== "" && (!Number.isFinite(weight) || weight < 0)) {
            return state;
          }
          return {
            entries: state.entries.map((item) =>
              item.id === id ? { ...item, weight } : item,
            ),
          };
        }),
      remove: (id) =>
        set((state) => ({
          entries: state.entries.filter((item) => item.id !== id),
        })),
      clear: () => set({ entries: [] }),
    }),
    {
      name: NUTRITION_STORAGE_KEY,
      version: 1,
      storage: createJSONStorage(() => safeLocalStorage),
      partialize: (state) => ({ entries: state.entries }),
      merge: (persistedState, currentState) => {
        if (!persistedState || typeof persistedState !== "object") {
          return currentState;
        }
        const rawEntries = (persistedState as { entries?: unknown }).entries;
        const sanitized = sanitizePersistedEntries(rawEntries);
        if (sanitized === null) {
          return currentState;
        }
        return {
          ...currentState,
          entries: sanitized,
        };
      },
    },
  ),
);
