export class ProtocolError extends Error {
    code;
    constructor(code, message, options) {
        super(message, options);
        this.name = "ProtocolError";
        this.code = code;
    }
}
//# sourceMappingURL=errors.js.map