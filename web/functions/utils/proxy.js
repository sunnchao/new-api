const DEFAULT_TARGET_URL = 'https://openai-replay.wochirou.com';
const MAX_BUFFERED_BODY_BYTES = 1024 * 1024; // 1 MiB

const normalizeTargetBase = (base) => {
  // Avoid accidental double slashes when concatenating.
  return String(base || '').replace(/\/+$/, '');
};

const isWebSocketUpgrade = (request) => {
  return request.headers.get('upgrade')?.trim().toLowerCase() === 'websocket';
};

const isReadableStreamBody = (body) => {
  return Boolean(body && typeof body.getReader === 'function');
};

const shouldBufferRequestBody = (request) => {
  const contentType = (request.headers.get('content-type') || '').toLowerCase();
  if (contentType.includes('multipart/form-data')) {
    return false;
  }

  const rawLength = request.headers.get('content-length')?.trim();
  if (!rawLength || !/^\d+$/.test(rawLength)) {
    return false;
  }

  return Number(rawLength) <= MAX_BUFFERED_BODY_BYTES;
};

/**
 * 通用的API代理处理函数
 * @param {Object} context - Cloudflare Functions上下文对象
 * @param {Object} options - 可选配置项
 * @param {string} options.targetUrl - 自定义目标URL，默认使用环境变量
 * @param {Object} options.headers - 额外的请求头
 * @param {Function} options.transformRequest - 请求转换函数
 * @param {Function} options.transformResponse - 响应转换函数
 * @returns {Promise<Response>} 代理后的响应
 */
export async function createProxyHandler(context, options = {}) {
  const {
    targetUrl = context?.env?.TARGET_URL || DEFAULT_TARGET_URL,
    headers: extraHeaders = {},
    transformRequest,
    transformResponse
  } = options;
  const functionRuntime = String(context.env.PROXY_FUNCTION_RUNTIME || 'auto').toLowerCase();
  const usesDecodedBodyRuntime = functionRuntime === 'edgeone' || functionRuntime === 'auto';

  const isRedirectStatus = (status) => {
    return status === 301 || status === 302 || status === 303 || status === 307 || status === 308;
  };

  const shouldIncludeBody = (method) => {
    const m = (method || '').toUpperCase();
    return m !== 'GET' && m !== 'HEAD';
  };

  const createProxyResponseHeaders = (
    headers,
    { removeDecodedBodyMetadata = false, preserveUpgradeHeaders = false } = {}
  ) => {
    const proxyHeaders = new Headers(headers);

    if (removeDecodedBodyMetadata) {
      // EdgeOne Makers may expose an already-decoded response body while
      // preserving upstream compression metadata. Do not forward stale metadata
      // that makes the browser decode the body again.
      proxyHeaders.delete('content-encoding');
      proxyHeaders.delete('content-length');
    }

    // Hop-by-hop headers describe a single transport connection and should not
    // be replayed by an application-level proxy, except Connection/Upgrade on
    // a 101 WebSocket upgrade response.
    if (!preserveUpgradeHeaders) {
      proxyHeaders.delete('connection');
      proxyHeaders.delete('upgrade');
    }
    proxyHeaders.delete('keep-alive');
    proxyHeaders.delete('proxy-authenticate');
    proxyHeaders.delete('proxy-authorization');
    proxyHeaders.delete('te');
    proxyHeaders.delete('trailer');
    proxyHeaders.delete('transfer-encoding');

    return proxyHeaders;
  };

  const fetchWithRedirects = async (initialUrl, requestInit, { maxRedirects = 5 } = {}) => {
    let currentUrl = initialUrl;
    let method = requestInit.method;
    let body = requestInit.body;
    let redirects = 0;

    const allowedHost = (() => {
      try {
        return new URL(initialUrl).host;
      } catch {
        return null;
      }
    })();

    // We handle redirects manually so we can replay buffered bodies safely.
    while (true) {
      const fetchInit = {
        ...requestInit,
        method,
        body,
        redirect: 'manual'
      };
      if (isReadableStreamBody(body)) {
        fetchInit.duplex = 'half';
      } else {
        delete fetchInit.duplex;
      }

      const response = await fetch(currentUrl, fetchInit);

      if (!isRedirectStatus(response.status)) {
        return response;
      }

      const location = response.headers.get('Location');
      if (!location) {
        return response;
      }

      if (redirects >= maxRedirects) {
        return response;
      }

      const nextUrl = new URL(location, currentUrl).toString();
      const nextHost = new URL(nextUrl).host;

      // Avoid leaking headers/body to an unexpected host via open redirects.
      if (allowedHost && nextHost !== allowedHost) {
        return response;
      }

      const shouldDowngradeToGet =
        response.status === 303 ||
        ((response.status === 301 || response.status === 302) &&
          String(method).toUpperCase() === 'POST');
      // A streamed body cannot be replayed once sent; return the redirect
      // response instead of retrying with an already-consumed stream.
      if (!shouldDowngradeToGet && isReadableStreamBody(body)) {
        return response;
      }

      if (context.env.NODE_ENV !== 'production') {
        console.log('Upstream redirect:', response.status, '->', nextUrl);
      }

      // We are going to follow, so we won't return this response.
      try {
        response.body?.cancel();
      } catch {
        // ignore
      }

      // Mirror fetch redirect behavior for 303 (and common 301/302 POST downgrade).
      if (shouldDowngradeToGet) {
        method = 'GET';
        body = undefined;
      }

      currentUrl = nextUrl;
      redirects += 1;
    }
  };

  // 获取原始请求的信息
  const { request } = context;
  const isWebSocketRequest = isWebSocketUpgrade(request);
  // 仅在存在自定义 transform 钩子时才 clone，避免无条件 tee/缓冲流式请求体。
  const hasTransformHooks =
    (transformRequest && typeof transformRequest === 'function') ||
    (transformResponse && typeof transformResponse === 'function');
  const requestForTransforms = hasTransformHooks ? request.clone() : null;
  const url = new URL(request.url);

  // 创建新的请求URL，包括查询字符串
  const newUrl = `${normalizeTargetBase(targetUrl)}${url.pathname}${url.search || ''}`;

  // 开发环境下输出日志
  if (context.env.NODE_ENV !== 'production') {
    console.log('Proxy request to:', newUrl);
  }

  // 准备新请求的头部
  const newHeaders = new Headers(request.headers);

  // 这些头部在代理请求里通常无意义/不可设置，避免潜在异常。
  newHeaders.delete('host');
  newHeaders.delete('content-length');
  if (usesDecodedBodyRuntime && !isWebSocketRequest) {
    newHeaders.delete('accept-encoding');
  }

  // 添加额外的请求头
  Object.entries(extraHeaders).forEach(([key, value]) => {
    newHeaders.set(key, value);
  });

  // 保持Cookie
  const cookies = request.headers.get('Cookie');
  if (cookies) {
    newHeaders.set('Cookie', cookies);
  }

  // 仅对已知体积较小且非 multipart 的请求缓冲 body 以支持 307/308 重放；
  // 其余请求直接透传 ReadableStream，避免全量内存缓冲。
  let requestBody;
  if (!isWebSocketRequest && shouldIncludeBody(request.method) && request.body) {
    requestBody = shouldBufferRequestBody(request)
      ? await request.arrayBuffer()
      : request.body;
  }

  let newRequestInit = {
    method: request.method,
    headers: newHeaders,
    body: requestBody,
    redirect: 'manual'
  };

  // 如果提供了请求转换函数，应用转换
  if (transformRequest && typeof transformRequest === 'function') {
    newRequestInit = await transformRequest(newRequestInit, requestForTransforms, context);
  }

  try {
    // 发送代理请求
    const response = await fetchWithRedirects(newUrl, newRequestInit);

    // 如果提供了响应转换函数，应用转换
    if (transformResponse && typeof transformResponse === 'function') {
      return await transformResponse(response, requestForTransforms, context);
    }

    if (response.status === 101) {
      if (response.webSocket) {
        return new Response(null, {
          status: 101,
          statusText: response.statusText,
          headers: createProxyResponseHeaders(response.headers, {
            removeDecodedBodyMetadata: false,
            preserveUpgradeHeaders: true
          }),
          webSocket: response.webSocket
        });
      }
      return response;
    }

    // 返回标准代理响应
    return new Response(response.body, {
      status: response.status,
      statusText: response.statusText,
      headers: createProxyResponseHeaders(response.headers, {
        removeDecodedBodyMetadata: usesDecodedBodyRuntime
      })
    });
  } catch (error) {
    // 错误处理
    console.error('Proxy request failed:', error);
    return new Response(
      JSON.stringify({
        error: 'Proxy request failed',
        message: error.message
      }),
      {
        status: 500,
        headers: {
          'Content-Type': 'application/json'
        }
      }
    );
  }
}

/**
 * 简化的代理处理函数，用于标准的代理场景
 * @param {Object} context - Cloudflare Functions上下文对象
 * @returns {Promise<Response>} 代理后的响应
 */
export async function handleProxyRequest(context) {
  return createProxyHandler(context);
}
