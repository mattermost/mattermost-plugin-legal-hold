import {render, screen} from '@testing-library/react';
import userEvent from '@testing-library/user-event';

import FilestoreSettings from './filestore_settings';

import Client from '@/client';

jest.mock('@/client', () => ({
    __esModule: true,
    default: {testAmazonS3Connection: jest.fn()},
}));

const SETTING_KEY = 'PluginSettings.Plugins.com+mattermost+plugin-legal-hold.amazons3bucketsettings';

const setup = (value?: {Enable?: boolean; DriverName?: string; Settings?: object; Azure?: object}) => {
    const onChange = jest.fn();
    render(
        <FilestoreSettings
            value={value as never}
            onChange={onChange}
        />,
    );
    return {onChange};
};

describe('FilestoreSettings', () => {
    test('hides store fields until a dedicated store is selected', async () => {
        const {onChange} = setup({Settings: {AmazonS3Bucket: 'bucket'}});
        expect(screen.queryByRole('textbox', {name: 'Amazon S3 Bucket'})).not.toBeInTheDocument();

        await userEvent.selectOptions(screen.getByLabelText('Filestore'), 'amazons3');

        expect(onChange).toHaveBeenCalledWith(SETTING_KEY, expect.objectContaining({
            DriverName: 'amazons3',
            Enable: true,
        }));
        expect(screen.getByRole('textbox', {name: 'Amazon S3 Bucket'})).toHaveValue('bucket');
    });

    test('keeps a saved enable flag as the dedicated S3 store', () => {
        setup({Enable: true, Settings: {AmazonS3Bucket: 'bucket'}});
        expect(screen.getByLabelText('Filestore')).toHaveValue('amazons3');
        expect(screen.getByRole('textbox', {name: 'Amazon S3 Bucket'})).toHaveValue('bucket');
    });

    test('reports a changed S3 field to the admin console', async () => {
        const {onChange} = setup({DriverName: 'amazons3', Enable: true});

        await userEvent.type(screen.getByRole('textbox', {name: 'Amazon S3 Region'}), 'eu');

        expect(onChange).toHaveBeenLastCalledWith(SETTING_KEY, expect.objectContaining({
            Settings: expect.objectContaining({AmazonS3Region: 'eu'}),
        }));
    });

    test('masks an existing secret key', () => {
        setup({
            DriverName: 'amazons3',
            Enable: true,
            Settings: {AmazonS3SecretAccessKey: 'real'},
        });

        expect(screen.getByRole('textbox', {name: 'Amazon S3 Secret Access Key'})).toHaveValue('*'.repeat(32));
    });

    test('shows the result of a successful connection test', async () => {
        (Client.testAmazonS3Connection as jest.Mock).mockResolvedValue({message: 'Connected'});
        setup({DriverName: 'amazons3', Enable: true});

        await userEvent.click(screen.getByRole('button', {name: 'Test connection'}));

        expect(await screen.findByRole('status')).toHaveTextContent('Connected');
    });

    test('shows the error of a failed connection test', async () => {
        (Client.testAmazonS3Connection as jest.Mock).mockRejectedValue(new Error('access denied'));
        setup({DriverName: 'amazons3', Enable: true});

        await userEvent.click(screen.getByRole('button', {name: 'Test connection'}));

        expect(await screen.findByRole('alert')).toHaveTextContent('access denied');
    });

    test('asks to save unsaved changes before it tests the connection', async () => {
        const save = document.createElement('button');
        save.id = 'saveSetting';
        document.body.appendChild(save);
        setup({DriverName: 'amazons3', Enable: true});

        await userEvent.click(screen.getByRole('button', {name: 'Test connection'}));

        expect(await screen.findByRole('alert')).toHaveTextContent('Please save the settings before testing the connection.');
        expect(Client.testAmazonS3Connection).not.toHaveBeenCalled();
        save.remove();
    });
});
