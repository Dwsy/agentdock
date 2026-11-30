import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import App from './App';
import { CodeHighlightProvider } from './components/CodeHighlightProvider';
import './index.css';

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <CodeHighlightProvider>
      <App />
    </CodeHighlightProvider>
  </StrictMode>,
);
