import { render } from 'preact';
import { App } from './App';
import { createHttpTransport } from './api';
import './styles.css';

const root = document.getElementById('app');
if (root) {
  render(<App transport={createHttpTransport()} />, root);
}
