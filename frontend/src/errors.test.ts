import { afterEach, expect, it, vi } from 'vitest';
import { ApiError, request } from './api';
import { errorText, localizeApiError } from './errors';
afterEach(() => vi.unstubAllGlobals());
it('maps status and field keys without rendering server wording', async () => {
    for (const message of ['Invalid email.', 'Changed English wording', '<script>private detail</script>']) {
        vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(JSON.stringify({message, fields:{email:'private English hint'}}), {status:400})));
        await expect(request('/auth/email/code','POST',{email:'bad'})).rejects.toThrow('Введіть коректну електронну адресу');
    }
});
it('maps existing conflict discriminators and rate limits', () => {
    expect(localizeApiError(409,'/auth/email/code')).toContain('гостьовий іспит');
    expect(localizeApiError(409,'/auth/email/verify')).toContain('початковим способом');
    expect(localizeApiError(409,'/me/identities/email/verify')).toContain('спосіб входу');
    expect(localizeApiError(409,'/practice/answers')).toContain('уже збережено');
    expect(localizeApiError(429,'/auth/email/verify')).toContain('Забагато спроб');
    expect(localizeApiError(400,'/auth/email/verify',{code:'any English hint'})).toContain('шестизначний код');
    expect(localizeApiError(400,'/practice/answers',{unsure:'bad'})).toContain('варіант відповіді');
});
it('uses a safe Ukrainian fallback for unexpected errors and unrecognized statuses', () => {
    expect(errorText(new Error('database password or English exception'))).toBe('Не вдалося виконати запит. Спробуйте ще раз.');
    expect(errorText(new ApiError(599))).toBe('Не вдалося виконати запит. Спробуйте ще раз.');
});
it('retains the terminal exam summary without showing API prose', async () => {
    const exam={id:'exam',state:'failed',end_reason:'expired'};
    vi.stubGlobal('fetch',vi.fn().mockResolvedValue(new Response(JSON.stringify({message:'Terminal conflict',exam}),{status:409})));
    await expect(request('/exams/exam')).rejects.toMatchObject({status:409,exam,message:'Іспит завершено. Перегляньте актуальний результат.'});
});
