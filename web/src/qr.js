import qrcode from 'qrcode-generator';

if (qrcode.stringToBytesFuncs && qrcode.stringToBytesFuncs['UTF-8']) {
    qrcode.stringToBytes = qrcode.stringToBytesFuncs['UTF-8'];
}

export function buildQRCodeDataURL(text, margin = 2) {
    const qr = qrcode(0, 'M');
    qr.addData(String(text || ''));
    qr.make();
    const svg = qr.createSvgTag({ cellSize: 4, margin, scalable: true });
    return `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}`;
}
