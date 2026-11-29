import React from 'react';
import { BrowserRouter, Navigate, Route, Routes } from 'react-router-dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { AppShell } from './components/Layout';
import { ProjectsPage } from './features/projects/ProjectsPage';
import { ScriptStudioPage } from './features/script/ScriptStudioPage';
import { AssetsVoicesPage } from './features/assets/AssetsVoicesPage';
import { CanvasStudioPage } from './features/canvas/CanvasStudioPage';
import { ReviewsPage } from './features/reviews/ReviewsPage';
import { PostStudioPage } from './features/post/PostStudioPage';
import { SettingsPage } from './features/settings/SettingsPage';
import { LessonsPage } from './features/lessons/LessonsPage';

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      refetchOnWindowFocus: false,
      retry: 1,
    },
  },
});

export function App() {
  return (
    <QueryClientProvider client={queryClient}>
      <BrowserRouter>
        <Routes>
          <Route element={<AppShell />}>
            <Route path="/" element={<Navigate to="/projects" replace />} />
            <Route path="/projects" element={<ProjectsPage />} />
            <Route path="/lessons" element={<LessonsPage />} />
            <Route path="/settings" element={<SettingsPage />} />
            <Route path="/projects/:projectId/canvas" element={<CanvasStudioPage />} />
            <Route path="/projects/:projectId/script" element={<ScriptStudioPage />} />
            <Route path="/projects/:projectId/assets" element={<AssetsVoicesPage />} />
            <Route path="/projects/:projectId/reviews" element={<ReviewsPage />} />
            <Route path="/projects/:projectId/post" element={<PostStudioPage />} />
            <Route path="*" element={<Navigate to="/projects" replace />} />
          </Route>
        </Routes>
      </BrowserRouter>
    </QueryClientProvider>
  );
}
