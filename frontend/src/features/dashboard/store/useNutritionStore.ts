import { create } from "zustand";

type Entry = { id: string; weight: number | "" };
type NutritionStore = {
  entries: Entry[];
  add: (id: string) => void;
  replace: (id: string, nextId: string) => void;
  update: (id: string, weight: number | "") => void;
  remove: (id: string) => void;
  clear: () => void;
};

export const useNutrition = create<NutritionStore>((set) => ({
  entries: [
    { id: "AR001", weight: 150 },
    { id: "FR005", weight: 100 },
    { id: "DR008", weight: 80 },
  ],
  add: (id) =>
    set((state) => ({
      entries: state.entries.some((item) => item.id === id)
        ? state.entries.map((item) =>
            item.id === id
              ? { ...item, weight: (Number(item.weight) || 0) + 100 }
              : item,
          )
        : [...state.entries, { id, weight: 100 }],
    })),
  replace: (id, nextId) =>
    set((state) => {
      if (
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
}));
