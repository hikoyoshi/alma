import { execFile } from 'child_process';
import fs from 'fs';
import os from 'os';
import path from 'path';
import { promisify } from 'util';
import { databaseService } from '../database-sqlite';

const execFileAsync = promisify(execFile);

async function transcribeAudioCloud(audioPath: string): Promise<string | null> {
    try {
        const { transcribeCloudFile } = await import('../speech');
        const out = await transcribeCloudFile(audioPath);
        return out?.text.trim() || null;
    } catch {
        return null;
    }
}

async function transcribeAudioLocal(audioPath: string, modelId: string, language: string): Promise<string | null> {
    const { whisperService } = await import('../whisper-service');
    if (!whisperService.isModelDownloaded(modelId)) return null;
    await whisperService.initialize(modelId, language);

    const tmpWav = path.join(os.tmpdir(), `alma-stt-${Date.now()}.wav`);
    try {
        await execFileAsync('ffmpeg', ['-y', '-i', audioPath, '-ac', '1', '-ar', '16000', '-f', 'wav', tmpWav], {
            timeout: 30000,
            windowsHide: true,
        });

        const wavBuffer = await fs.promises.readFile(tmpWav);
        const dataIdx = wavBuffer.indexOf(Buffer.from('data'));
        if (dataIdx > 0) {
            const dataSize = wavBuffer.readUInt32LE(dataIdx + 4);
            const dataStart = dataIdx + 8;
            const pcm = wavBuffer.subarray(dataStart, dataStart + dataSize);
            const samples = new Int16Array(pcm.buffer, pcm.byteOffset, Math.floor(pcm.byteLength / 2));
            const float32 = new Float32Array(samples.length);
            for (let i = 0; i < samples.length; i++) float32[i] = samples[i] / 32768;

            return (await whisperService.transcribe(float32, 16000)).trim();
        }
        return null;
    } finally {
        await fs.promises.rm(tmpWav, { force: true });
    }
}

/**
 * What is said in a voice message the Go server got from a chat: by the cloud
 * speech provider when one is picked (skipCloud: Go already asked it), else by
 * the local whisper model, which lives in this process. '' when neither can.
 */
export async function transcribeVoiceFile(file: string, skipCloud: boolean): Promise<string> {
    const cloud = skipCloud ? null : await transcribeAudioCloud(file);
    if (cloud) return cloud;
    const row = databaseService.getSettings();
    const whisper = row ? (JSON.parse(row.settingsData) as { whisper?: { model?: string; language?: string } }).whisper : undefined;
    return (await transcribeAudioLocal(file, whisper?.model || 'base', whisper?.language || 'auto')) ?? '';
}
