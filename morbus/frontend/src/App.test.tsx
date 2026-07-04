import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, vi, test, expect } from 'vitest';
import App from './App';
import { ToastProvider } from './ToastContext';
import * as BackendApp from '../wailsjs/go/main/App';

vi.mock('../wailsjs/go/main/App', () => ({
  AddDeviceWithDefaults: vi.fn().mockResolvedValue(null),
  SaveConfig: vi.fn().mockResolvedValue({ saved: true }),
  LoadConfig: vi.fn().mockResolvedValue({ loaded: true, activeDeviceID: 'loaded_device', deviceIDs: ['loaded_device'] }),
  GetDeviceConfig: vi.fn().mockResolvedValue({
    id: 'loaded_device',
    conn_id: 'loaded_conn',
    slave_id: 3,
    groups: {
      holding_regs: { id: 'holding_regs', modbus_table: 3, definitions: [] },
    },
  }),
}));

let runtimeListeners: Record<string, (...args: any[]) => void> = {};

beforeEach(() => {
  vi.clearAllMocks();
  runtimeListeners = {};
  (window as any).runtime.EventsOnMultiple = vi.fn((eventName: string, callback: (...args: any[]) => void) => {
    runtimeListeners[eventName] = callback;
    return () => {};
  });
});

test('clicking Save exports the current configuration through the backend file dialog', async () => {
  vi.mocked(BackendApp.SaveConfig).mockResolvedValueOnce({ saved: true } as any);

  render(
    <ToastProvider>
      <App />
    </ToastProvider>
  );

  await userEvent.click(screen.getByRole('button', { name: /Save/i }));

  await waitFor(() => {
    expect(BackendApp.SaveConfig).toHaveBeenCalledOnce();
  });
  expect(await screen.findByText('Configuration saved successfully')).toBeInTheDocument();
});

test('cancelled Save does not show a saved successfully toast', async () => {
  vi.mocked(BackendApp.SaveConfig).mockResolvedValueOnce({ saved: false } as any);

  render(
    <ToastProvider>
      <App />
    </ToastProvider>
  );

  await userEvent.click(screen.getByRole('button', { name: /Save/i }));

  await waitFor(() => {
    expect(BackendApp.SaveConfig).toHaveBeenCalledOnce();
  });
  expect(screen.queryByText('Configuration saved successfully')).not.toBeInTheDocument();
});

test('clicking Load imports a configuration and refreshes the Register Browser device', async () => {
  render(
    <ToastProvider>
      <App />
    </ToastProvider>
  );

  await userEvent.click(screen.getByRole('button', { name: /Load/i }));

  await waitFor(() => {
    expect(BackendApp.LoadConfig).toHaveBeenCalledOnce();
    expect(BackendApp.GetDeviceConfig).toHaveBeenCalledWith('loaded_device');
  });
  expect(screen.getByRole('heading', { name: /Register Browser/i })).toBeInTheDocument();
});

test('loading a configuration refreshes the Register Browser even when the active device id is unchanged', async () => {
  const activeDeviceID = 'tcp://127.0.0.1:5020_1';
  vi.mocked(BackendApp.LoadConfig).mockResolvedValueOnce({
    loaded: true,
    activeDeviceID,
    deviceIDs: [activeDeviceID],
  });

  render(
    <ToastProvider>
      <App />
    </ToastProvider>
  );

  await userEvent.click(screen.getByRole('button', { name: /Add Device/i }));
  const addDeviceButtons = screen.getAllByRole('button', { name: /Add Device/i });
  await userEvent.click(addDeviceButtons[0]);
  await userEvent.click(screen.getByRole('button', { name: /Register Browser/i }));

  await waitFor(() => {
    expect(BackendApp.GetDeviceConfig).toHaveBeenCalledWith(activeDeviceID);
  });
  vi.mocked(BackendApp.GetDeviceConfig).mockClear();

  await userEvent.click(screen.getByRole('button', { name: /Load/i }));

  await waitFor(() => {
    expect(BackendApp.GetDeviceConfig).toHaveBeenCalledWith(activeDeviceID);
  });
});

test('loading an empty configuration clears the active device from the UI', async () => {
  vi.mocked(BackendApp.LoadConfig).mockResolvedValueOnce({
    loaded: true,
    activeDeviceID: '',
    deviceIDs: [],
  });

  render(
    <ToastProvider>
      <App />
    </ToastProvider>
  );

  await userEvent.click(screen.getByRole('button', { name: /Add Device/i }));
  const addDeviceButtons = screen.getAllByRole('button', { name: /Add Device/i });
  await userEvent.click(addDeviceButtons[0]);

  await waitFor(() => {
    expect(screen.getAllByText(/tcp:\/\/127\.0\.0\.1:5020/i).length).toBeGreaterThan(0);
  });

  await userEvent.click(screen.getByRole('button', { name: /Load/i }));

  await waitFor(() => {
    expect(screen.getByText(/No devices connected/i)).toBeInTheDocument();
  });
});

test('watch list shows the register group name instead of its hidden identity', async () => {
  vi.mocked(BackendApp.GetDeviceConfig).mockResolvedValue({
    id: 'dev1',
    conn_id: 'conn1',
    slave_id: 1,
    groups: [
      {
        id: 'grp_hidden_123',
        name: 'Pump Settings',
        modbus_table: 3,
        definitions: [
          { id: 'def_speed', name: 'Speed', register: 7, count: 1, data_type: 'uint16' },
        ],
      },
    ],
  } as any);

  render(
    <ToastProvider>
      <App />
    </ToastProvider>
  );

  await userEvent.click(screen.getByRole('button', { name: /Register Browser/i }));
  await screen.findByText('Pump Settings');
  await userEvent.click(screen.getByTitle('Add to Watch List'));
  await userEvent.click(screen.getByRole('button', { name: /Watch List/i }));

  expect(screen.getByText('Pump Settings')).toBeInTheDocument();
  expect(screen.getByText('400007')).toBeInTheDocument();
  expect(screen.queryByText('grp_hidden_123')).not.toBeInTheDocument();
  expect(screen.queryByText('def_speed')).not.toBeInTheDocument();
});

test('empty polling payloads do not mark a device connected before any register read succeeds', async () => {
  render(
    <ToastProvider>
      <App />
    </ToastProvider>
  );

  act(() => {
    runtimeListeners.modbusData?.({ device_id: 'dev1', data: {} });
  });

  expect(screen.getByText('Offline')).toBeInTheDocument();

  act(() => {
    runtimeListeners.modbusData?.({ device_id: 'dev1', data: { group1: { def1: { value: 7 } } } });
  });

  expect(screen.getByText('Connected')).toBeInTheDocument();
});

test('adding a device initializes backend defaults from the connection form', async () => {
  render(
    <ToastProvider>
      <App />
    </ToastProvider>
  );

  await userEvent.click(screen.getByRole('button', { name: /Add Device/i }));
  const addDeviceButtons = screen.getAllByRole('button', { name: /Add Device/i });
  await userEvent.click(addDeviceButtons[0]);

  await waitFor(() => {
    expect(BackendApp.AddDeviceWithDefaults).toHaveBeenCalledWith('tcp://127.0.0.1:5020', 1);
  });
});
